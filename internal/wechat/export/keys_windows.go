//go:build wxhelper && windows

package export

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	hexKeyPattern    = regexp.MustCompile(`x'([0-9a-fA-F]{64,192})'`)
	configKeyPattern = regexp.MustCompile(`[xX]'([0-9a-fA-F]{64,192})'`)
)

var configCipherName = []byte("com.Tencent.WCDB.Config.Cipher")

var configCipherMask = []byte{
	0xd2, 0xc7, 0x44, 0x24, 0x58, 0x02, 0x00, 0x00, 0x00, 0x48, 0x89, 0x44, 0x24, 0x50, 0x48, 0x8b,
	0x45, 0x00, 0x48, 0x84, 0x4c, 0x24, 0x48, 0x89, 0x44, 0x24, 0x40, 0x48, 0x58, 0x4c, 0x24,
}

const (
	readableProtect = windows.PAGE_READONLY | windows.PAGE_READWRITE | windows.PAGE_EXECUTE |
		windows.PAGE_EXECUTE_READ | windows.PAGE_EXECUTE_READWRITE | windows.PAGE_EXECUTE_WRITECOPY | windows.PAGE_WRITECOPY
	maxUserAddress = uintptr(0x0000800000000000)
)

type memoryRegion struct {
	base uintptr
	size uintptr
}

// ExtractKeys scans the running WeChat process for verified database keys.
// Every candidate is checked with page 1 HMAC before it is saved.
func ExtractKeys(ctx context.Context, config Config, progress func(Progress)) (keyFile, error) {
	files, salts, err := collectDBFiles(config.DBDir)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, errors.New("export: no databases found")
	}
	remaining := make(map[string]bool, len(salts))
	for salt := range salts {
		remaining[salt] = true
	}
	keys := make(keyFile)
	pids, err := wechatPIDs()
	if err != nil {
		return nil, err
	}
	report(progress, Progress{Stage: StageKeys, Detail: "Weixin.exe", Total: len(pids)})
	for index, pid := range pids {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		handle, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, pid)
		if err != nil {
			report(progress, Progress{Stage: StageKeys, Detail: fmt.Sprintf("pid %d: access denied", pid), Done: index + 1, Total: len(pids)})
			continue
		}
		regions, err := readableRegions(handle)
		if err == nil {
			scanConfigCipher(handle, regions, files, remaining, keys)
			if len(remaining) > 0 {
				scanLegacyKeys(handle, regions, files, remaining, keys)
			}
		}
		_ = windows.CloseHandle(handle)
		report(progress, Progress{Stage: StageKeys, Detail: fmt.Sprintf("pid %d", pid), Done: index + 1, Total: len(pids)})
		if len(remaining) == 0 {
			break
		}
	}
	if len(keys) == 0 {
		return nil, errors.New("export: no verified database keys found; sign in to WeChat and retry")
	}
	for _, file := range files {
		if info, ok := keys[file.Rel]; ok {
			info.Salt = file.Salt
			info.SizeMB = float64(file.Size) / 1024 / 1024
			keys[file.Rel] = info
		}
	}
	keys["_db_dir"] = KeyInfo{DBDir: config.DBDir}
	return keys, nil
}

func wechatPIDs() ([]uint32, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafeSizeOfProcessEntry())}
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return nil, err
	}
	var pids []uint32
	for {
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "Weixin.exe") {
			pids = append(pids, entry.ProcessID)
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			break
		}
	}
	if len(pids) == 0 {
		return nil, errors.New("export: Weixin.exe is not running")
	}
	return pids, nil
}

func unsafeSizeof(value any) uintptr {
	return unsafe.Sizeof(value)
}

func unsafeSizeOfProcessEntry() int {
	return int(unsafe.Sizeof(windows.ProcessEntry32{}))
}

func readableRegions(handle windows.Handle) ([]memoryRegion, error) {
	var regions []memoryRegion
	address := uintptr(0)
	var info windows.MemoryBasicInformation
	for address < 0x7FFFFFFFFFFF {
		if err := windows.VirtualQueryEx(handle, address, &info, unsafe.Sizeof(info)); err != nil {
			break
		}
		if info.State == windows.MEM_COMMIT && info.Protect&readableProtect != 0 &&
			info.Protect&windows.PAGE_GUARD == 0 && info.Protect&windows.PAGE_NOACCESS == 0 &&
			info.RegionSize > 0 && info.RegionSize < 500*1024*1024 {
			regions = append(regions, memoryRegion{base: info.BaseAddress, size: info.RegionSize})
		}
		next := info.BaseAddress + info.RegionSize
		if next <= address {
			break
		}
		address = next
	}
	return regions, nil
}

func readMemory(handle windows.Handle, address uintptr, size uintptr) []byte {
	if size == 0 || size > 64*1024*1024 {
		return nil
	}
	buffer := make([]byte, size)
	var read uintptr
	if err := windows.ReadProcessMemory(handle, address, &buffer[0], size, &read); err != nil {
		return nil
	}
	return buffer[:read]
}

type memoryChunk struct {
	base uintptr
	data []byte
}

func forEachChunk(handle windows.Handle, regions []memoryRegion, chunkSize, overlap int, visit func(uintptr, []byte) bool) {
	for _, region := range regions {
		for offset := uintptr(0); offset < region.size; {
			size := region.size - offset
			if size > uintptr(chunkSize) {
				size = uintptr(chunkSize)
			}
			data := readMemory(handle, region.base+offset, size)
			if len(data) > 0 {
				if !visit(region.base+offset, data) {
					return
				}
			}
			step := size
			if overlap > 0 && size > uintptr(overlap) {
				step = size - uintptr(overlap)
			}
			if step == 0 {
				break
			}
			offset += step
		}
	}
}

func scanLegacyKeys(handle windows.Handle, regions []memoryRegion, files []dbFile, remaining map[string]bool, keys keyFile) {
	forEachChunk(handle, regions, 2*1024*1024, 0, func(base uintptr, data []byte) bool {
		for _, match := range hexKeyPattern.FindAllSubmatch(data, -1) {
			run := strings.ToLower(string(match[1]))
			if len(run) < 96 || len(remaining) == 0 {
				continue
			}
			encKey, err := hex.DecodeString(run[:64])
			if err != nil || !probableKey(encKey) {
				continue
			}
			salt := run[64:96]
			if !remaining[salt] {
				continue
			}
			for _, file := range files {
				if file.Salt == salt && verifyEncKey(encKey, file.Page1) {
					keys[file.Rel] = KeyInfo{EncKey: hex.EncodeToString(encKey)}
					delete(remaining, salt)
					break
				}
			}
		}
		return len(remaining) > 0
	})
}

func scanConfigCipher(handle windows.Handle, regions []memoryRegion, files []dbFile, remaining map[string]bool, keys keyFile) {
	var needleAddresses []uintptr
	forEachChunk(handle, regions, 2*1024*1024, len(configCipherName)-1, func(base uintptr, data []byte) bool {
		for offset := 0; offset+len(configCipherName) <= len(data); offset++ {
			if bytes.Equal(data[offset:offset+len(configCipherName)], configCipherName) {
				needleAddresses = append(needleAddresses, base+uintptr(offset))
			}
		}
		return true
	})
	if len(needleAddresses) == 0 {
		return
	}
	patterns := make([][]byte, 0, len(needleAddresses))
	seenPointer := make(map[uintptr]bool)
	seenCandidate := make(map[string]bool)
	for _, address := range needleAddresses {
		pattern := make([]byte, 16)
		binary.LittleEndian.PutUint64(pattern[:8], uint64(address))
		binary.LittleEndian.PutUint64(pattern[8:], uint64(len(configCipherName)))
		patterns = append(patterns, pattern)
	}
	forEachChunk(handle, regions, 2*1024*1024, 0x80, func(base uintptr, data []byte) bool {
		if len(remaining) == 0 {
			return false
		}
		for _, pattern := range patterns {
			for offset := 0; offset+len(pattern) <= len(data); {
				position := bytes.Index(data[offset:], pattern)
				if position < 0 {
					break
				}
				offset += position
				qaddr := base + uintptr(offset)
				if qaddr < 0x10 {
					offset++
					continue
				}
				node := readMemory(handle, qaddr-0x10, 0x50)
				if len(node) < 0x40 {
					offset++
					continue
				}
				// The string object must point back at one of the needle addresses.
				found := false
				for _, address := range needleAddresses {
					if binary.LittleEndian.Uint64(node[0x10:0x18]) == uint64(address) {
						found = true
						break
					}
				}
				if !found || binary.LittleEndian.Uint64(node[0x18:0x20]) != uint64(len(configCipherName)) {
					offset++
					continue
				}
				configPointer := uintptr(binary.LittleEndian.Uint64(node[0x28:0x30]))
				if configPointer < 0x10000 || configPointer >= maxUserAddress || seenPointer[configPointer] {
					offset++
					continue
				}
				seenPointer[configPointer] = true
				object := readMemory(handle, configPointer+0x88, 0x28)
				if len(object) < 0x18 {
					offset++
					continue
				}
				dataPointer := uintptr(binary.LittleEndian.Uint64(object[0x8:0x10]))
				dataLength := binary.LittleEndian.Uint64(object[0x10:0x18])
				if dataLength == 0 || dataLength > 1024 || dataPointer < 0x10000 || dataPointer >= maxUserAddress {
					offset++
					continue
				}
				blob := readMemory(handle, dataPointer, uintptr(dataLength))
				if len(blob) == 0 {
					offset++
					continue
				}
				decoded := xorRepeat(blob, configCipherMask)
				for _, match := range configKeyPattern.FindAllSubmatch(decoded, -1) {
					run := strings.ToLower(string(match[1]))
					starts := []int{0}
					if len(run) > 96 {
						for start := 0; start+64 <= len(run); start += 32 {
							starts = append(starts, start)
						}
						starts = append(starts, len(run)-64)
					}
					for _, start := range starts {
						if start < 0 || start+64 > len(run) {
							continue
						}
						encHex := run[start : start+64]
						if seenCandidate[encHex] {
							continue
						}
						seenCandidate[encHex] = true
						encKey, err := hex.DecodeString(encHex)
						if err != nil || !probableKey(encKey) {
							continue
						}
						salts := make([]string, 0, 1)
						if start+96 <= len(run) {
							salts = append(salts, run[start+64:start+96])
						} else {
							for salt := range remaining {
								salts = append(salts, salt)
							}
						}
						for _, salt := range salts {
							if !remaining[salt] {
								continue
							}
							for _, file := range files {
								if file.Salt == salt && verifyEncKey(encKey, file.Page1) {
									keys[file.Rel] = KeyInfo{EncKey: encHex}
									delete(remaining, salt)
									break
								}
							}
						}
					}
				}
				offset++
			}
		}
		return len(remaining) > 0
	})
}

func probableKey(key []byte) bool {
	if len(key) != keySize {
		return false
	}
	seen := make(map[byte]bool)
	for _, value := range key {
		seen[value] = true
	}
	return len(seen) >= 15
}

func xorRepeat(data, mask []byte) []byte {
	out := make([]byte, len(data))
	for index, value := range data {
		out[index] = value ^ mask[index%len(mask)]
	}
	return out
}
