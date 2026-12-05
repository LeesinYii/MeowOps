package speech

import (
	"encoding/binary"
)

// wavHeaderSize is the 44-byte canonical PCM header: RIFF, fmt, data.
const wavHeaderSize = 44

// EncodeWAV wraps signed 16-bit little-endian PCM in a WAV container.
//
// A recogniser will not take raw samples: the header is what says how fast to
// play them, and a file without it is read at the wrong rate and comes back as
// noise. The header is written from scratch rather than with a library because
// this is the whole of what is needed.
func EncodeWAV(pcm []byte, sampleRate, channels int) []byte {
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	if channels <= 0 {
		channels = 1
	}
	const bitsPerSample = 16
	blockAlign := channels * bitsPerSample / 8
	byteRate := sampleRate * blockAlign
	dataLen := len(pcm)

	out := make([]byte, wavHeaderSize+dataLen)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+dataLen))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16) // fmt chunk size
	binary.LittleEndian.PutUint16(out[20:22], 1)  // PCM
	binary.LittleEndian.PutUint16(out[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(out[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(out[28:32], uint32(byteRate))
	binary.LittleEndian.PutUint16(out[32:34], uint16(blockAlign))
	binary.LittleEndian.PutUint16(out[34:36], bitsPerSample)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(dataLen))
	copy(out[wavHeaderSize:], pcm)
	return out
}

// PCMBytes turns a duration into the number of bytes a stream of that length
// holds, which is how the recorder reserves its buffer.
func PCMBytes(duration int, sampleRate, channels int) int {
	return duration * sampleRate * channels * 2
}
