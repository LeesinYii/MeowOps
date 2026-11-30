package workbench

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/systemtools"
)

// The System tools page is a local, Windows-only catalog page: it lists the
// machine's processes, the processes holding a file, and the endpoints the
// machine has open. The data comes from internal/systemtools, whose non-Windows
// build answers Supported() false, and the page then has no menu row at all.
//
// Scanning is deliberately not part of a paint. A refresh starts a goroutine,
// the result comes back on a buffered channel, and the paint that declares the
// page applies it. The page asks for a frame every systemToolsRefreshInterval
// while it is visible, and asks for nothing while it is not: there is no ticker
// and no resident worker, so the page costs nothing when it is closed.

const (
	// systemToolsRefreshInterval is the default cadence when a person has not
	// picked one; the page stores the chosen interval in the session state.
	systemToolsRefreshInterval = 2 * time.Second
	systemToolsRowHeight       = 34
	systemToolsHeaderHeight    = 48
	systemToolsToolbarHeight   = 38
	systemToolsTabHeight       = 34
)

// systemToolsSupported says whether this build has a data source for the page.
func systemToolsSupported() bool { return systemtools.Supported() }

// systemToolRefreshInterval is the interval the person picked, or the 2 second
// default. RequestFrameIn and the scan gate both read it, so changing the choice
// changes when the next scan happens without restarting the page.
func (state *State) systemToolRefreshInterval() time.Duration {
	if interval := state.systemTools.refreshInterval; interval > 0 {
		return interval
	}
	return systemToolsRefreshInterval
}

func systemToolRefreshSeconds(interval time.Duration) int {
	seconds := int(interval / time.Second)
	if seconds <= 0 {
		return 2
	}
	return seconds
}

// systemToolSystemProcess is the definition behind the "hide system processes"
// eye: a process running in Windows session 0. User applications live in their
// own session, so this excludes services and the kernel without guessing from
// executable names or working-set size.
func systemToolSystemProcess(process systemtools.Process) bool {
	return process.SessionIDKnown && process.SessionID == 0
}

func (state *State) systemToolProcessHidden(process systemtools.Process) bool {
	return state.systemTools.hideSystem && systemToolSystemProcess(process)
}

func systemToolProcessMatches(node systemToolProcessNode, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(node.display), query) ||
		strings.Contains(strings.ToLower(node.exe), query) ||
		strings.Contains(strings.ToLower(node.process.Name), query) ||
		strings.Contains(strings.ToLower(node.process.ExecutablePath), query) ||
		strings.Contains(strings.ToLower(node.process.CommandLine), query) ||
		strings.Contains(strings.ToLower(node.process.Service), query) {
		return true
	}
	return strings.Contains(fmt.Sprint(node.process.PID), query)
}

type systemToolTab uint8

const (
	systemToolProcesses systemToolTab = iota
	systemToolFileLocks
	systemToolConnections
	systemToolServices
	systemToolStartup
	systemToolMemory
	systemToolHistory
	systemToolTabCount
)

// systemToolServiceFilter narrows the Services table to the states a person
// usually looks for: everything, running, or stopped.
type systemToolServiceFilter uint8

const (
	systemToolAllServices systemToolServiceFilter = iota
	systemToolRunningServices
	systemToolStoppedServices
)

// systemToolStartupFilter narrows the Startup table by where the entry lives.
type systemToolStartupFilter uint8

const (
	systemToolAllStartup systemToolStartupFilter = iota
	systemToolRegistryStartup
	systemToolFolderStartup
)

// systemToolHistoryRange is the window the History page charts.
type systemToolHistoryRange uint8

const (
	systemToolHistoryFiveMinutes systemToolHistoryRange = iota
	systemToolHistoryHour
	systemToolHistoryDay
	systemToolHistoryWeek
)

func (r systemToolHistoryRange) duration() time.Duration {
	switch r {
	case systemToolHistoryHour:
		return time.Hour
	case systemToolHistoryDay:
		return 24 * time.Hour
	case systemToolHistoryWeek:
		return 7 * 24 * time.Hour
	}
	return 5 * time.Minute
}

func (r systemToolHistoryRange) labelIndex() int { return int(r) }

func systemToolTabName(tab systemToolTab) string {
	switch tab {
	case systemToolFileLocks:
		return "file-locks"
	case systemToolConnections:
		return "connections"
	case systemToolServices:
		return "services"
	case systemToolStartup:
		return "startup"
	case systemToolMemory:
		return "memory"
	case systemToolHistory:
		return "history"
	}
	return "processes"
}

func systemToolTabFromString(value string) (systemToolTab, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "processes":
		return systemToolProcesses, true
	case "file-locks":
		return systemToolFileLocks, true
	case "connections":
		return systemToolConnections, true
	case "services":
		return systemToolServices, true
	case "startup":
		return systemToolStartup, true
	case "memory":
		return systemToolMemory, true
	case "history":
		return systemToolHistory, true
	}
	return systemToolProcesses, false
}

func systemToolHistoryRangeName(r systemToolHistoryRange) string {
	switch r {
	case systemToolHistoryHour:
		return "1h"
	case systemToolHistoryDay:
		return "1d"
	case systemToolHistoryWeek:
		return "7d"
	}
	return "5m"
}

func systemToolHistoryRangeFromString(value string) systemToolHistoryRange {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1h":
		return systemToolHistoryHour
	case "1d":
		return systemToolHistoryDay
	case "7d":
		return systemToolHistoryWeek
	}
	return systemToolHistoryFiveMinutes
}

type systemToolProcessRowKind uint8

const (
	systemToolProcessLine systemToolProcessRowKind = iota
	systemToolProcessGroup
)

// systemToolProcessView is how the process page arranges its rows: the default
// applications tree with application and background groups, a plain process
// tree rooted at the machine's top processes, or a flat sortable list.
type systemToolProcessView uint8

const (
	systemToolViewApplications systemToolProcessView = iota
	systemToolViewTree
	systemToolViewList
)

// systemToolProcessSort names the process column the list is ordered by.
type systemToolProcessSort uint8

const (
	systemToolSortName systemToolProcessSort = iota
	systemToolSortPID
	systemToolSortCPU
	systemToolSortMemory
	systemToolSortRead
	systemToolSortWrite
)

func systemToolProcessViewName(view systemToolProcessView) string {
	switch view {
	case systemToolViewTree:
		return "tree"
	case systemToolViewList:
		return "list"
	}
	return "applications"
}

func systemToolProcessViewFromString(value string) systemToolProcessView {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "tree":
		return systemToolViewTree
	case "list":
		return systemToolViewList
	}
	return systemToolViewApplications
}

type systemToolProcessRow struct {
	kind      systemToolProcessRowKind
	group     int
	process   systemtools.Process
	display   string
	exe       string
	depth     int
	children  int
	cpu       float64
	memory    uint64
	readRate  float64
	writeRate float64
	gpu       float64
	expanded  bool
}

// systemToolProcessNode is one process in the tree the page keeps. The visible
// rows are a walk of these nodes, so folding a row away never loses its subtree.
type systemToolProcessNode struct {
	process         systemtools.Process
	group           uint32
	groupID         int
	parentPID       uint32
	children        []int
	treeChildren    []int
	descendants     int
	treeDescendants int
	cpu             float64
	readRate        float64
	writeRate       float64
	gpu             float64
	display         string
	exe             string
}

type systemToolConnectionRow struct {
	connection systemtools.Connection
	name       string
}

type systemToolStartupRow struct {
	item systemtools.StartupItem
}

type systemToolProcessSample struct {
	ticks   uint64
	created uint64
	read    uint64
	write   uint64
}

type systemToolsSnapshot struct {
	kind         systemToolTab
	at           time.Time
	processes    []systemtools.Process
	connections  []systemtools.Connection
	services     []systemtools.Service
	startup      []systemtools.StartupItem
	memory       systemtools.MemoryDetails
	names        map[uint32]string
	applications map[uint32]string
	network      systemtools.NetworkStats
	networkErr   error
	gpu          float64
	gpuProcesses map[uint32]float64
	gpuAvailable bool
	gpuErr       error
	err          error
}

type systemToolLockSnapshot struct {
	generation uint64
	paths      []string
	report     systemtools.LockReport
	err        error
}

// systemToolsState is everything the page keeps between paints. Its channels are
// created on the first refresh so a State that never opens the page owns nothing.
type systemToolsState struct {
	tab systemToolTab

	jobRunning bool
	results    chan systemToolsSnapshot
	last       [systemToolTabCount]time.Time

	processRows       []systemToolProcessRow
	processQuery      ui.Field
	processQueryShown string
	processNodes      []systemToolProcessNode
	processRoots      []int
	processTreeRoots  []int
	processView       systemToolProcessView
	processSort       systemToolProcessSort
	processSortDesc   bool
	treeExpanded      bool
	hideSystem        bool
	refreshInterval   time.Duration
	expandedProcesses map[uint32]bool
	collapsedGroups   map[int]bool
	pinnedProcesses   map[uint32]bool
	pinnedKeys        map[string]bool
	suspended         map[uint32]bool
	processMenu       bool
	processMenuPID    uint32
	processMenuAt     gfx.Point
	processCount      int
	processShown      int
	processVisible    int
	connectionRows    []systemToolConnectionRow
	prevCPU           map[uint32]systemToolProcessSample
	prevAt            time.Time

	serviceQuery      ui.Field
	serviceQueryShown string
	serviceFilter     systemToolServiceFilter
	services          []systemtools.Service
	serviceRows       []systemtools.Service
	serviceError      string
	selectedService   int
	servicePicked     bool
	serviceActionErr  string
	serviceBusy       string
	serviceResults    chan string

	startupQuery      ui.Field
	startupQueryShown string
	startupFilter     systemToolStartupFilter
	startupRows       []systemToolStartupRow
	startupItems      []systemtools.StartupItem
	startupError      string
	selectedStartup   int
	startupPicked     bool
	startupActionErr  string

	historyRange systemToolHistoryRange

	memory      systemtools.MemoryDetails
	memoryError string

	metricCPU            float64
	metricMemory         uint64
	machineCPU           float64
	machineMemory        uint64
	machineRead          float64
	machineWrite         float64
	metricRead           float64
	metricWrite          float64
	metricGPU            float64
	metricReceived       float64
	metricSent           float64
	machineGPU           float64
	gpuAvailable         bool
	gpuErr               error
	metricHistoryCPU     []float64
	metricHistoryMemory  []float64
	metricHistoryDisk    []float64
	metricHistoryNetwork []float64
	metricHistoryGPU     []float64
	prevNetwork          systemtools.NetworkStats
	prevNetworkAt        time.Time

	processError    string
	connectionError string

	selectedPID        uint32
	selectedConnection int
	connectionPicked   bool

	lockPaths      []string
	lockReport     systemtools.LockReport
	lockError      string
	lockRunning    bool
	lockGeneration uint64
	lockResults    chan systemToolLockSnapshot

	confirmKill uint32
	killTree    bool

	drop           ui.FileDropState
	processList    ui.ListState
	connectionList ui.ListState
	serviceList    ui.ListState
	startupList    ui.ListState
}

// pumpSystemTools applies results that finished since the last paint and starts
// a scan when the visible tab's data is older than the refresh interval.
func (state *State) pumpSystemTools() {
	tools := &state.systemTools
	if tools.results != nil {
		for {
			select {
			case snapshot := <-tools.results:
				state.applySystemToolsSnapshot(snapshot)
			default:
				goto drained
			}
		}
	}
drained:
	if tools.lockResults != nil {
		for {
			select {
			case snapshot := <-tools.lockResults:
				state.applySystemToolLockSnapshot(snapshot)
			default:
				goto locksDrained
			}
		}
	}
locksDrained:
	if tools.serviceResults != nil {
		for {
			select {
			case message := <-tools.serviceResults:
				tools.serviceBusy = ""
				tools.serviceActionErr = message
				tools.last[systemToolServices] = time.Time{}
				if message == "" {
					state.startSystemToolScan(systemToolServices)
				}
			default:
				goto servicesDrained
			}
		}
	}
servicesDrained:
	if tools.tab == systemToolFileLocks || tools.tab == systemToolHistory {
		return
	}
	if tools.jobRunning {
		return
	}
	if last := tools.last[tools.tab]; !last.IsZero() && time.Since(last) < state.systemToolRefreshInterval() {
		return
	}
	state.startSystemToolScan(tools.tab)
}

func (state *State) startSystemToolScan(kind systemToolTab) {
	tools := &state.systemTools
	if tools.results == nil {
		tools.results = make(chan systemToolsSnapshot, 1)
	}
	tools.jobRunning = true
	invalidate := state.options.Invalidate
	results := tools.results
	go func() {
		snapshot := systemToolsSnapshot{kind: kind}
		switch kind {
		case systemToolProcesses:
			snapshot.processes, snapshot.err = systemtools.Processes()
			// A machine whose window enumeration fails still has a process
			// table; the grouping then falls back to the background list.
			snapshot.applications, _ = systemtools.ApplicationWindows()
			// Interface counters share the scan and drive the network card.
			snapshot.network, snapshot.networkErr = systemtools.NetworkCounters()
			snapshot.gpu, snapshot.gpuAvailable, snapshot.gpuErr = systemtools.GPUUtilization()
			snapshot.gpuProcesses = systemtools.GPUProcessUsage()
		case systemToolConnections:
			snapshot.connections, snapshot.err = systemtools.Connections()
			snapshot.names, _ = systemtools.ProcessNames()
		case systemToolServices:
			snapshot.services, snapshot.err = systemtools.Services()
		case systemToolStartup:
			snapshot.startup, snapshot.err = systemtools.StartupItems()
		case systemToolMemory:
			snapshot.memory, snapshot.err = systemtools.MemoryInfo()
		}
		snapshot.at = time.Now()
		select {
		case results <- snapshot:
		default:
			// A result is already waiting; the next paint takes it and asks
			// again. Dropping here keeps a scan from queueing behind a stale one.
		}
		if invalidate != nil {
			invalidate()
		}
	}()
}

func (state *State) applySystemToolsSnapshot(snapshot systemToolsSnapshot) {
	tools := &state.systemTools
	tools.jobRunning = false
	tools.last[snapshot.kind] = snapshot.at
	switch snapshot.kind {
	case systemToolProcesses:
		if snapshot.err != nil {
			tools.processError = snapshot.err.Error()
			break
		}
		tools.processError = ""
		if len(tools.pinnedProcesses) > 0 {
			alive := make(map[uint32]bool, len(snapshot.processes))
			for _, process := range snapshot.processes {
				alive[process.PID] = true
			}
			for pid := range tools.pinnedProcesses {
				if !alive[pid] {
					delete(tools.pinnedProcesses, pid)
				}
			}
			for pid := range tools.suspended {
				if !alive[pid] {
					delete(tools.suspended, pid)
				}
			}
		}
		if len(tools.pinnedKeys) > 0 {
			if tools.pinnedProcesses == nil {
				tools.pinnedProcesses = map[uint32]bool{}
			}
			for _, process := range snapshot.processes {
				if tools.pinnedKeys[systemToolPinKey(process)] {
					tools.pinnedProcesses[process.PID] = true
				}
			}
		}
		if tools.processMenuPID != 0 {
			alive := false
			for _, process := range snapshot.processes {
				if process.PID == tools.processMenuPID {
					alive = true
					break
				}
			}
			if !alive {
				tools.processMenu = false
				tools.processMenuPID = 0
			}
		}
		if snapshot.networkErr == nil {
			elapsed := float64(0)
			if !tools.prevNetworkAt.IsZero() {
				elapsed = snapshot.at.Sub(tools.prevNetworkAt).Seconds()
			}
			if elapsed > 0 {
				if snapshot.network.Received >= tools.prevNetwork.Received {
					tools.metricReceived = float64(snapshot.network.Received-tools.prevNetwork.Received) / elapsed
				}
				if snapshot.network.Sent >= tools.prevNetwork.Sent {
					tools.metricSent = float64(snapshot.network.Sent-tools.prevNetwork.Sent) / elapsed
				}
			} else {
				tools.metricReceived, tools.metricSent = 0, 0
			}
			tools.prevNetwork, tools.prevNetworkAt = snapshot.network, snapshot.at
		}
		rows, nodes, roots, next, at := state.buildSystemToolProcessRows(snapshot.processes, snapshot.applications, snapshot.at, tools.prevCPU, tools.prevAt, snapshot.gpuProcesses)
		tools.processRows, tools.processNodes, tools.processRoots = rows, nodes, roots
		tools.processCount = len(snapshot.processes)
		tools.machineCPU, tools.machineMemory, tools.machineRead, tools.machineWrite = 0, 0, 0, 0
		for _, node := range nodes {
			tools.machineCPU += node.cpu
			tools.machineMemory += node.process.WorkingSet
			tools.machineRead += node.readRate
			tools.machineWrite += node.writeRate
		}
		tools.machineGPU, tools.gpuAvailable, tools.gpuErr = snapshot.gpu, snapshot.gpuAvailable, snapshot.gpuErr
		if tools.processView != systemToolViewApplications || tools.processQueryShown != "" {
			state.rebuildSystemToolProcessRows()
		} else {
			state.recomputeSystemToolProcessMetrics(nil)
			tools.processVisible = 0
			for _, node := range tools.processNodes {
				if !state.systemToolProcessHidden(node.process) {
					tools.processVisible++
				}
			}
		}
		tools.processShown = countSystemToolProcessRows(tools.processRows)
		tools.prevCPU, tools.prevAt = next, at
		tools.metricHistoryCPU = appendMetricHistory(tools.metricHistoryCPU, tools.machineCPU)
		tools.metricHistoryMemory = appendMetricHistory(tools.metricHistoryMemory, float64(tools.machineMemory))
		tools.metricHistoryDisk = appendMetricHistory(tools.metricHistoryDisk, tools.machineRead+tools.machineWrite)
		tools.metricHistoryNetwork = appendMetricHistory(tools.metricHistoryNetwork, tools.metricReceived+tools.metricSent)
		tools.metricHistoryGPU = appendMetricHistory(tools.metricHistoryGPU, tools.machineGPU)
		if tools.selectedPID != 0 {
			tools.selectedPID = state.keepSystemToolProcessSelection(tools.selectedPID)
		}
	case systemToolConnections:
		if snapshot.err != nil {
			tools.connectionError = snapshot.err.Error()
			break
		}
		tools.connectionError = ""
		tools.connectionRows = state.buildSystemToolConnectionRows(snapshot.connections, snapshot.names)
		if tools.connectionPicked && tools.selectedConnection >= len(tools.connectionRows) {
			tools.selectedConnection = 0
			tools.connectionPicked = false
		}
	case systemToolServices:
		if snapshot.err != nil {
			tools.serviceError = snapshot.err.Error()
			break
		}
		tools.serviceError = ""
		tools.services = snapshot.services
		if tools.selectedService >= len(tools.services) {
			tools.selectedService = 0
			tools.servicePicked = false
		}
	case systemToolStartup:
		if snapshot.err != nil {
			tools.startupError = snapshot.err.Error()
			break
		}
		tools.startupError = ""
		tools.startupItems = snapshot.startup
		tools.startupRows = buildSystemToolStartupRows(snapshot.startup, strings.TrimSpace(tools.startupQuery.Text()), tools.startupFilter)
		if tools.selectedStartup >= len(tools.startupRows) {
			tools.selectedStartup = 0
			tools.startupPicked = false
		}
	case systemToolMemory:
		if snapshot.err != nil {
			tools.memoryError = snapshot.err.Error()
			break
		}
		tools.memoryError = ""
		tools.memory = snapshot.memory
	}
}

func (state *State) buildSystemToolProcessRows(processes []systemtools.Process, applications map[uint32]string, at time.Time, previous map[uint32]systemToolProcessSample, previousAt time.Time, gpuProcesses map[uint32]float64) ([]systemToolProcessRow, []systemToolProcessNode, []int, map[uint32]systemToolProcessSample, time.Time) {
	cpu := make(map[uint32]float64, len(processes))
	read := make(map[uint32]float64, len(processes))
	write := make(map[uint32]float64, len(processes))
	next := make(map[uint32]systemToolProcessSample, len(processes))
	elapsed := float64(0)
	if !previousAt.IsZero() {
		elapsed = at.Sub(previousAt).Seconds()
	}
	cores := float64(max(1, runtime.NumCPU()))
	for _, process := range processes {
		next[process.PID] = systemToolProcessSample{
			ticks: process.CPUTime, created: process.CreateTime,
			read: process.DiskRead, write: process.DiskWrite,
		}
		if elapsed <= 0 {
			continue
		}
		before, ok := previous[process.PID]
		if !ok || before.created != process.CreateTime || process.CPUTime < before.ticks {
			continue
		}
		delta := float64(process.CPUTime-before.ticks) / 1e7 // 100ns ticks to seconds
		cpu[process.PID] = min(100, delta/elapsed/cores*100)
		if process.DiskRead >= before.read {
			read[process.PID] = min(1<<40, float64(process.DiskRead-before.read)/elapsed)
		}
		if process.DiskWrite >= before.write {
			write[process.PID] = min(1<<40, float64(process.DiskWrite-before.write)/elapsed)
		}
	}

	known := make(map[uint32]int, len(processes))
	parent := make(map[uint32]uint32, len(processes))
	for index, process := range processes {
		known[process.PID] = index
	}
	if state.systemTools.pinnedProcesses == nil {
		state.systemTools.pinnedProcesses = map[uint32]bool{}
	}
	for _, process := range processes {
		value := process.ParentPID
		if _, ok := known[value]; !ok || value == process.PID {
			value = 0
		}
		parent[process.PID] = value
	}
	// A recycled PID can leave a parent cycle in the toolhelp snapshot. Treat
	// such a process as a root instead of letting the tree walk forever.
	for pid := range parent {
		seen := map[uint32]bool{pid: true}
		for current := parent[pid]; current != 0; current = parent[current] {
			if seen[current] {
				parent[pid] = 0
				break
			}
			seen[current] = true
		}
	}

	titleFor := func(pid uint32) (string, bool) {
		title, ok := applications[pid]
		if !ok {
			return "", false
		}
		title = strings.TrimSpace(title)
		if title == "" {
			return "", false
		}
		return title, true
	}
	// appRoot finds the nearest process in this process's ancestry that owns a
	// visible window. An application root is its own match; only helpers that
	// have no window of their own follow their parent up to the app.
	appRoot := func(pid uint32) (uint32, bool) {
		visited := map[uint32]bool{}
		for current := pid; current != 0; current = parent[current] {
			if visited[current] {
				break
			}
			visited[current] = true
			if _, ok := titleFor(current); ok {
				return current, true
			}
		}
		return 0, false
	}
	topRoot := func(pid uint32) uint32 {
		visited := map[uint32]bool{}
		current := pid
		for {
			if visited[current] {
				return current
			}
			visited[current] = true
			next := parent[current]
			if next == 0 {
				return current
			}
			current = next
		}
	}

	groups := make(map[uint32]uint32, len(processes))
	groupIDs := make(map[uint32]int, len(processes))
	for _, process := range processes {
		group, ok := appRoot(process.PID)
		if ok {
			groups[process.PID] = group
			groupIDs[process.PID] = 0
			continue
		}
		group = topRoot(process.PID)
		groups[process.PID] = group
		groupIDs[process.PID] = 1
	}
	// Background roots that share an executable name become one row, the way a
	// task manager lists "Bash 3" rather than three identically named roots.
	// Their own children stay in the tree and folding the row still shows them.
	representatives := make(map[string]uint32, len(processes))
	for _, process := range processes {
		if groupIDs[process.PID] != 1 {
			continue
		}
		root := groups[process.PID]
		rootProcess := processes[known[root]]
		key := strings.ToLower(strings.TrimSuffix(rootProcess.Name, ".exe"))
		if representative, ok := representatives[key]; ok {
			groups[process.PID] = representative
			continue
		}
		representatives[key] = root
	}

	nodes := make([]systemToolProcessNode, len(processes))
	for index, process := range processes {
		nodes[index] = systemToolProcessNode{
			process:   process,
			group:     groups[process.PID],
			groupID:   groupIDs[process.PID],
			parentPID: parent[process.PID],
		}
	}
	// treeChildren is the real parent chain, independent of the application and
	// background grouping. The process tree view walks this instead of children.
	for _, process := range processes {
		value := parent[process.PID]
		if value == 0 {
			continue
		}
		parentIndex, ok := known[value]
		if !ok {
			continue
		}
		nodes[parentIndex].treeChildren = append(nodes[parentIndex].treeChildren, known[process.PID])
	}
	for _, process := range processes {
		value := parent[process.PID]
		if value == 0 || groups[process.PID] != groups[value] {
			continue
		}
		parentIndex, ok := known[value]
		if !ok {
			continue
		}
		nodes[parentIndex].children = append(nodes[parentIndex].children, known[process.PID])
	}
	// A background root that shares its name with the representative is attached
	// below that representative; its own subtree follows it.
	for _, process := range processes {
		node := nodes[known[process.PID]]
		if node.groupID != 1 || node.process.PID == node.group {
			continue
		}
		rootIndex, ok := known[node.group]
		if !ok || groups[parent[process.PID]] == node.group {
			continue
		}
		nodes[rootIndex].children = append(nodes[rootIndex].children, known[process.PID])
	}

	appRoots := make([]int, 0, 16)
	backgroundRoots := make([]int, 0, 16)
	for index, node := range nodes {
		if node.group != node.process.PID {
			continue
		}
		rootIndex, ok := known[node.group]
		if !ok || rootIndex != index {
			continue
		}
		if node.groupID == 0 {
			appRoots = append(appRoots, index)
		} else {
			backgroundRoots = append(backgroundRoots, index)
		}
	}
	rootDisplay := func(index int) (string, string) {
		node := nodes[index]
		exe := node.process.Name
		if node.groupID == 0 {
			if title, ok := titleFor(node.process.PID); ok {
				title = systemToolWindowTitle(title, exe)
				if title != "" {
					return title, exe
				}
			}
		}
		return systemToolFriendlyName(exe), exe
	}
	for index := range nodes {
		nodes[index].display = systemToolFriendlyName(nodes[index].process.Name)
		nodes[index].exe = nodes[index].process.Name
	}
	for _, root := range append(appRoots, backgroundRoots...) {
		nodes[root].display, nodes[root].exe = rootDisplay(root)
	}

	counts := make(map[int]int, len(nodes))
	var countTree func(int) int
	countTree = func(index int) int {
		if value, ok := counts[index]; ok {
			return value
		}
		total := 0
		for _, child := range nodes[index].children {
			total += 1 + countTree(child)
		}
		counts[index] = total
		return total
	}
	for index := range nodes {
		countTree(index)
	}
	treeCounts := make(map[int]int, len(nodes))
	var countTreeChildren func(int) int
	countTreeChildren = func(index int) int {
		if value, ok := treeCounts[index]; ok {
			return value
		}
		total := 0
		for _, child := range nodes[index].treeChildren {
			total += 1 + countTreeChildren(child)
		}
		treeCounts[index] = total
		return total
	}
	for index := range nodes {
		countTreeChildren(index)
	}
	for index := range nodes {
		nodes[index].descendants = counts[index]
		nodes[index].treeDescendants = treeCounts[index]
		nodes[index].cpu = cpu[nodes[index].process.PID]
		nodes[index].readRate = read[nodes[index].process.PID]
		nodes[index].writeRate = write[nodes[index].process.PID]
		nodes[index].gpu = gpuProcesses[nodes[index].process.PID]
	}
	for index := range nodes {
		state.sortSystemToolNodeIndexes(nodes, nodes[index].children)
		state.sortSystemToolNodeIndexes(nodes, nodes[index].treeChildren)
	}
	appRoots = state.sortSystemToolNodeIndexes(nodes, appRoots)
	backgroundRoots = state.sortSystemToolNodeIndexes(nodes, backgroundRoots)
	treeRoots := make([]int, 0, len(nodes))
	for index, node := range nodes {
		if node.parentPID == 0 {
			treeRoots = append(treeRoots, index)
		}
	}
	treeRoots = state.sortSystemToolNodeIndexes(nodes, treeRoots)
	appRoots = state.filterSystemToolRoots(nodes, appRoots)
	backgroundRoots = state.filterSystemToolRoots(nodes, backgroundRoots)
	treeRoots = state.filterSystemToolRoots(nodes, treeRoots)
	state.systemTools.processTreeRoots = treeRoots

	if state.systemTools.expandedProcesses == nil {
		state.systemTools.expandedProcesses = map[uint32]bool{}
	}
	if state.systemTools.collapsedGroups == nil {
		state.systemTools.collapsedGroups = map[int]bool{}
	}
	rows := make([]systemToolProcessRow, 0, len(processes)+4)
	var appendTree func(index, depth int)
	appendTree = func(index, depth int) {
		node := nodes[index]
		if state.systemToolProcessHidden(node.process) {
			return
		}
		expanded := state.systemTools.expandedProcesses[node.process.PID]
		rows = append(rows, systemToolProcessRow{
			kind: systemToolProcessLine, group: node.groupID, process: node.process,
			display: node.display, exe: node.exe, depth: depth, children: node.descendants,
			cpu: node.cpu, memory: node.process.WorkingSet,
			readRate: node.readRate, writeRate: node.writeRate,
			expanded: expanded,
		})
		if !expanded {
			return
		}
		for _, child := range nodes[index].children {
			appendTree(child, depth+1)
		}
	}
	appendGroup := func(groupID int, roots []int, label string) {
		if len(roots) == 0 {
			return
		}
		totalCPU, totalMemory, totalRead, totalWrite := float64(0), uint64(0), float64(0), float64(0)
		totalGPU := float64(0)
		totalCount := 0
		for _, node := range nodes {
			if node.groupID != groupID || state.systemToolProcessHidden(node.process) {
				continue
			}
			totalCount++
			totalCPU += cpu[node.process.PID]
			totalMemory += node.process.WorkingSet
			totalRead += read[node.process.PID]
			totalWrite += write[node.process.PID]
			totalGPU = max(totalGPU, gpuProcesses[node.process.PID])
		}
		badge := len(roots)
		if groupID == 1 {
			badge = totalCount
		}
		rows = append(rows, systemToolProcessRow{
			kind: systemToolProcessGroup, group: groupID, display: label,
			children: badge, cpu: totalCPU, memory: totalMemory,
			readRate: totalRead, writeRate: totalWrite, gpu: totalGPU,
		})
		if state.systemTools.collapsedGroups[groupID] {
			return
		}
		for _, rootIndex := range roots {
			appendTree(rootIndex, 0)
		}
	}
	appendGroup(0, appRoots, state.messages.SystemToolsApplications)
	appendGroup(1, backgroundRoots, state.messages.SystemToolsBackground)

	roots := append(append([]int(nil), appRoots...), backgroundRoots...)
	return rows, nodes, roots, next, at
}

func appendMetricHistory(history []float64, value float64) []float64 {
	const limit = 32
	history = append(history, value)
	if len(history) > limit {
		history = append([]float64(nil), history[len(history)-limit:]...)
	}
	return history
}

func systemToolWindowTitle(title, exe string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	// Terminal windows often title themselves with the current directory or
	// command line. The executable's name is the stable label in that case.
	if len([]rune(title)) > 26 || strings.ContainsAny(title, `/\`) {
		return ""
	}
	if strings.EqualFold(strings.TrimSuffix(title, ".exe"), strings.TrimSuffix(exe, ".exe")) {
		return ""
	}
	return title
}

func systemToolFriendlyName(exe string) string {
	name := strings.TrimSuffix(exe, ".exe")
	if name == "" {
		return exe
	}
	if strings.EqualFold(name, "System") {
		return "System"
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// rebuildSystemToolProcessRows redraws the list after a group, a view, a sort
// column, the hide-system eye, or the search changes. It reuses the last
// snapshot and never rescans the machine.
func (state *State) rebuildSystemToolProcessRows() {
	tools := &state.systemTools
	if len(tools.processNodes) == 0 {
		return
	}
	query := strings.ToLower(strings.TrimSpace(tools.processQueryShown))
	needed := make(map[int]bool, len(tools.processNodes))
	matched := make(map[int]bool, len(tools.processNodes))
	var markChildren func(index int, children []int) bool
	markChildren = func(index int, children []int) bool {
		node := tools.processNodes[index]
		if state.systemToolProcessHidden(node.process) {
			return false
		}
		if systemToolProcessMatches(node, query) {
			needed[index], matched[index] = true, true
		}
		for _, child := range children {
			if markChildren(child, tools.systemToolProcessChildren(child)) {
				needed[index] = true
			}
		}
		return needed[index]
	}
	if query != "" && tools.processView != systemToolViewList {
		for _, root := range tools.systemToolRoots() {
			markChildren(root, tools.systemToolProcessChildren(root))
		}
	}
	for index := range tools.processNodes {
		state.sortSystemToolNodeIndexes(tools.processNodes, tools.processNodes[index].children)
		state.sortSystemToolNodeIndexes(tools.processNodes, tools.processNodes[index].treeChildren)
	}
	tools.processRoots = state.sortSystemToolNodeIndexes(tools.processNodes, tools.processRoots)
	tools.processTreeRoots = state.sortSystemToolNodeIndexes(tools.processNodes, tools.processTreeRoots)

	rowFor := func(node systemToolProcessNode, depth int, children int, expanded bool) systemToolProcessRow {
		if tools.processView == systemToolViewTree {
			children = node.treeDescendants
		}
		return systemToolProcessRow{
			kind: systemToolProcessLine, group: node.groupID, process: node.process,
			display: node.display, exe: node.exe, depth: depth, children: children,
			cpu: node.cpu, memory: node.process.WorkingSet,
			readRate: node.readRate, writeRate: node.writeRate, gpu: node.gpu, expanded: expanded,
		}
	}
	rows := make([]systemToolProcessRow, 0, len(tools.processNodes)+4)
	var appendTree func(int, int)
	appendTree = func(index, depth int) {
		node := tools.processNodes[index]
		if state.systemToolProcessHidden(node.process) {
			return
		}
		if query != "" && !needed[index] {
			return
		}
		expanded := query != "" || tools.expandedProcesses[node.process.PID]
		rows = append(rows, rowFor(node, depth, node.descendants, expanded))
		if !expanded {
			return
		}
		for _, child := range tools.systemToolProcessChildren(index) {
			appendTree(child, depth+1)
		}
	}
	appendGroup := func(groupID int, roots []int, label string) {
		if len(roots) == 0 {
			return
		}
		totalCPU, totalMemory, totalRead, totalWrite := float64(0), uint64(0), float64(0), float64(0)
		totalGPU := float64(0)
		totalCount := 0
		for index := range tools.processNodes {
			node := tools.processNodes[index]
			if node.groupID != groupID || state.systemToolProcessHidden(node.process) {
				continue
			}
			if query != "" && !needed[index] {
				continue
			}
			totalCount++
			totalCPU += node.cpu
			totalMemory += node.process.WorkingSet
			totalRead += node.readRate
			totalWrite += node.writeRate
			totalGPU = max(totalGPU, node.gpu)
		}
		badge := len(roots)
		if groupID == 1 {
			badge = totalCount
		}
		rows = append(rows, systemToolProcessRow{
			kind: systemToolProcessGroup, group: groupID, display: label,
			children: badge, cpu: totalCPU, memory: totalMemory,
			readRate: totalRead, writeRate: totalWrite, gpu: totalGPU,
		})
		if tools.collapsedGroups[groupID] {
			return
		}
		for _, root := range roots {
			appendTree(root, 0)
		}
	}

	switch tools.processView {
	case systemToolViewList:
		indexes := make([]int, 0, len(tools.processNodes))
		for index := range tools.processNodes {
			node := tools.processNodes[index]
			if state.systemToolProcessHidden(node.process) {
				continue
			}
			if query != "" && !systemToolProcessMatches(node, query) {
				continue
			}
			indexes = append(indexes, index)
			if query != "" {
				matched[index] = true
			}
		}
		state.sortSystemToolNodeIndexes(tools.processNodes, indexes)
		for _, index := range indexes {
			rows = append(rows, rowFor(tools.processNodes[index], 0, 0, false))
		}
	case systemToolViewTree:
		for _, root := range tools.processTreeRoots {
			appendTree(root, 0)
		}
	default:
		apps, background := make([]int, 0, 16), make([]int, 0, 16)
		for _, root := range tools.processRoots {
			if query != "" && !needed[root] {
				continue
			}
			if tools.processNodes[root].groupID == 0 {
				apps = append(apps, root)
				continue
			}
			background = append(background, root)
		}
		appendGroup(0, apps, state.messages.SystemToolsApplications)
		appendGroup(1, background, state.messages.SystemToolsBackground)
	}
	tools.processRows = rows
	visible := 0
	for index, node := range tools.processNodes {
		if state.systemToolProcessHidden(node.process) {
			continue
		}
		if query != "" && !matched[index] {
			continue
		}
		visible++
	}
	tools.processVisible = visible
	metricSet := needed
	if tools.processView == systemToolViewList {
		metricSet = matched
	}
	if query == "" {
		metricSet = nil
	}
	state.recomputeSystemToolProcessMetrics(metricSet)
	tools.processShown = countSystemToolProcessRows(rows)
	if tools.selectedPID != 0 {
		tools.selectedPID = state.keepSystemToolProcessSelection(tools.selectedPID)
		tools.processList.Select(state.indexOfSystemToolProcess(tools.selectedPID))
	}
}

func (tools *systemToolsState) systemToolRoots() []int {
	if tools.processView == systemToolViewTree {
		return tools.processTreeRoots
	}
	return tools.processRoots
}

func (tools *systemToolsState) systemToolProcessChildren(index int) []int {
	if tools.processView == systemToolViewTree {
		return tools.processNodes[index].treeChildren
	}
	return tools.processNodes[index].children
}

// recomputeSystemToolProcessMetrics sums only the nodes the current search and
// eye leave visible, so the cards agree with the rows after filtering.
func (state *State) recomputeSystemToolProcessMetrics(visible map[int]bool) {
	tools := &state.systemTools
	tools.metricCPU, tools.metricMemory = 0, 0
	tools.metricRead, tools.metricWrite = 0, 0
	tools.metricGPU = 0
	for index, node := range tools.processNodes {
		if state.systemToolProcessHidden(node.process) {
			continue
		}
		if visible != nil && !visible[index] {
			continue
		}
		tools.metricCPU += node.cpu
		tools.metricMemory += node.process.WorkingSet
		tools.metricRead += node.readRate
		tools.metricWrite += node.writeRate
		tools.metricGPU = max(tools.metricGPU, node.gpu)
	}
}

func systemToolPinKey(process systemtools.Process) string {
	if process.ExecutablePath != "" {
		return strings.ToLower(process.ExecutablePath)
	}
	return strings.ToLower(process.Name)
}

func systemToolPinKeys(keys []string) map[string]bool {
	if len(keys) == 0 {
		return nil
	}
	out := make(map[string]bool, len(keys))
	for _, key := range keys {
		key = strings.ToLower(strings.TrimSpace(key))
		if key != "" {
			out[key] = true
		}
	}
	return out
}

func (state *State) savedSystemToolPins() []string {
	keys := make([]string, 0, len(state.systemTools.pinnedKeys))
	for key := range state.systemTools.pinnedKeys {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// sortSystemToolNodeIndexes orders roots or siblings by the selected column.
// Pins always stay above the rest, even when the sort is descending, so a
// column click never hides the rows a person marked as worth watching.
func (state *State) sortSystemToolNodeIndexes(nodes []systemToolProcessNode, indexes []int) []int {
	tools := &state.systemTools
	sort.SliceStable(indexes, func(i, j int) bool {
		left, right := nodes[indexes[i]], nodes[indexes[j]]
		leftPinned, rightPinned := tools.pinnedProcesses[left.process.PID], tools.pinnedProcesses[right.process.PID]
		if leftPinned != rightPinned {
			return leftPinned
		}
		less := false
		equal := false
		switch tools.processSort {
		case systemToolSortPID:
			less, equal = left.process.PID < right.process.PID, left.process.PID == right.process.PID
		case systemToolSortCPU:
			less, equal = left.cpu < right.cpu, left.cpu == right.cpu
		case systemToolSortMemory:
			less, equal = left.process.WorkingSet < right.process.WorkingSet, left.process.WorkingSet == right.process.WorkingSet
		case systemToolSortRead:
			less, equal = left.readRate < right.readRate, left.readRate == right.readRate
		case systemToolSortWrite:
			less, equal = left.writeRate < right.writeRate, left.writeRate == right.writeRate
		default:
			leftName, rightName := strings.ToLower(left.display), strings.ToLower(right.display)
			less, equal = strings.Compare(leftName, rightName) < 0, leftName == rightName
		}
		if equal {
			return left.process.PID < right.process.PID
		}
		if tools.processSortDesc {
			return !less
		}
		return less
	})
	return indexes
}

func (state *State) filterSystemToolRoots(nodes []systemToolProcessNode, indexes []int) []int {
	out := indexes[:0]
	for _, index := range indexes {
		if state.systemToolProcessHidden(nodes[index].process) {
			continue
		}
		out = append(out, index)
	}
	return out
}

func countSystemToolProcessRows(rows []systemToolProcessRow) int {
	count := 0
	for _, row := range rows {
		if row.kind == systemToolProcessLine {
			count++
		}
	}
	return count
}

func (state *State) buildSystemToolConnectionRows(connections []systemtools.Connection, names map[uint32]string) []systemToolConnectionRow {
	rows := make([]systemToolConnectionRow, 0, len(connections))
	for _, connection := range connections {
		rows = append(rows, systemToolConnectionRow{connection: connection, name: names[connection.PID]})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		left, right := rows[i].connection, rows[j].connection
		if left.LocalPort != right.LocalPort {
			return left.LocalPort < right.LocalPort
		}
		if left.Protocol != right.Protocol {
			return left.Protocol < right.Protocol
		}
		if left.PID != right.PID {
			return left.PID < right.PID
		}
		return left.Local < right.Local
	})
	return rows
}

func buildSystemToolStartupRows(items []systemtools.StartupItem, query string, filter systemToolStartupFilter) []systemToolStartupRow {
	rows := make([]systemToolStartupRow, 0, len(items))
	for _, item := range items {
		if filter == systemToolRegistryStartup && item.Kind != "registry" {
			continue
		}
		if filter == systemToolFolderStartup && item.Kind != "folder" {
			continue
		}
		if query != "" {
			haystack := strings.ToLower(item.Name + " " + item.Command + " " + item.Source)
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		rows = append(rows, systemToolStartupRow{item: item})
	}
	return rows
}

func (state *State) buildSystemToolServiceRows() []systemtools.Service {
	tools := &state.systemTools
	query := strings.ToLower(strings.TrimSpace(tools.serviceQuery.Text()))
	rows := make([]systemtools.Service, 0, len(tools.services))
	for _, service := range tools.services {
		switch tools.serviceFilter {
		case systemToolRunningServices:
			if service.StateCode != 4 {
				continue
			}
		case systemToolStoppedServices:
			if service.StateCode != 1 {
				continue
			}
		}
		if query != "" {
			haystack := strings.ToLower(service.Name + " " + service.DisplayName + " " + service.BinaryPath + " " + service.Account + " " + service.Description)
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		rows = append(rows, service)
	}
	return rows
}

func (state *State) selectedSystemToolService() (systemtools.Service, bool) {
	tools := &state.systemTools
	if !tools.servicePicked || tools.selectedService < 0 || tools.selectedService >= len(tools.serviceRows) {
		return systemtools.Service{}, false
	}
	return tools.serviceRows[tools.selectedService], true
}

func (state *State) selectedSystemToolStartup() (systemtools.StartupItem, bool) {
	tools := &state.systemTools
	if !tools.startupPicked || tools.selectedStartup < 0 || tools.selectedStartup >= len(tools.startupRows) {
		return systemtools.StartupItem{}, false
	}
	return tools.startupRows[tools.selectedStartup].item, true
}

func (state *State) keepSystemToolProcessSelection(pid uint32) uint32 {
	if pid == 0 {
		return 0
	}
	for _, row := range state.systemTools.processRows {
		if row.process.PID == pid {
			return pid
		}
	}
	return 0
}

func (state *State) selectedSystemToolProcess() (systemtools.Process, bool) {
	tools := &state.systemTools
	if tools.selectedPID == 0 {
		return systemtools.Process{}, false
	}
	for _, row := range tools.processRows {
		if row.process.PID == tools.selectedPID {
			return row.process, true
		}
	}
	return systemtools.Process{}, false
}

// setSystemToolTab changes the page's tab and forgets nothing: each tab keeps
// its last result, so going back is instant and the next refresh is due then.
func (state *State) setSystemToolTab(tab systemToolTab) {
	if tab >= systemToolTabCount || state.systemTools.tab == tab {
		return
	}
	state.systemTools.tab = tab
	state.systemTools.confirmKill = 0
	state.systemTools.processMenu = false
	state.systemTools.processMenuPID = 0
	state.systemTools.processList.Select(state.indexOfSystemToolProcess(state.systemTools.selectedPID))
	state.systemTools.connectionList.Select(state.systemTools.selectedConnection)
	state.systemTools.serviceList.Select(state.systemTools.selectedService)
	state.systemTools.startupList.Select(state.systemTools.selectedStartup)
}

func (state *State) indexOfSystemToolProcess(pid uint32) int {
	if pid == 0 {
		return 0
	}
	for index, row := range state.systemTools.processRows {
		if row.process.PID == pid {
			return index
		}
	}
	return 0
}

func (state *State) selectSystemToolProcess(row int) {
	tools := &state.systemTools
	if row < 0 || row >= len(tools.processRows) {
		tools.selectedPID = 0
		state.systemTools.processList.Select(0)
		return
	}
	tools.selectedPID = tools.processRows[row].process.PID
	state.systemTools.processList.Select(row)
	tools.confirmKill = 0
}

func (state *State) selectSystemToolConnection(row int) {
	if row < 0 || row >= len(state.systemTools.connectionRows) {
		state.systemTools.selectedConnection = 0
		state.systemTools.connectionPicked = false
		state.systemTools.connectionList.Select(0)
		return
	}
	state.systemTools.selectedConnection = row
	state.systemTools.connectionPicked = true
	state.systemTools.connectionList.Select(row)
}

// systemToolsFileLockZone is the drop target and the "choose a file" button.
func (state *State) systemToolsClick(id gfx.ID) bool {
	if !systemToolsSupported() {
		return false
	}
	tools := &state.systemTools
	switch {
	case id == hitSystemToolsTabProcesses:
		state.setSystemToolTab(systemToolProcesses)
	case id == hitSystemToolsTabFileLocks:
		state.setSystemToolTab(systemToolFileLocks)
	case id == hitSystemToolsTabConnections:
		state.setSystemToolTab(systemToolConnections)
	case id == hitSystemToolsTabServices:
		state.setSystemToolTab(systemToolServices)
	case id == hitSystemToolsTabStartup:
		state.setSystemToolTab(systemToolStartup)
	case id == hitSystemToolsTabMemory:
		state.setSystemToolTab(systemToolMemory)
	case id == hitSystemToolsTabHistory:
		state.setSystemToolTab(systemToolHistory)
	case id == hitSystemToolsServiceAll:
		state.setSystemToolServiceFilter(systemToolAllServices)
	case id == hitSystemToolsServiceRunning:
		state.setSystemToolServiceFilter(systemToolRunningServices)
	case id == hitSystemToolsServiceStopped:
		state.setSystemToolServiceFilter(systemToolStoppedServices)
	case id == hitSystemToolsStartupAll:
		tools.startupFilter = systemToolAllStartup
		tools.startupRows = buildSystemToolStartupRows(tools.startupItems, strings.TrimSpace(tools.startupQuery.Text()), tools.startupFilter)
	case id == hitSystemToolsStartupRegistry:
		tools.startupFilter = systemToolRegistryStartup
		tools.startupRows = buildSystemToolStartupRows(tools.startupItems, strings.TrimSpace(tools.startupQuery.Text()), tools.startupFilter)
	case id == hitSystemToolsStartupFolder:
		tools.startupFilter = systemToolFolderStartup
		tools.startupRows = buildSystemToolStartupRows(tools.startupItems, strings.TrimSpace(tools.startupQuery.Text()), tools.startupFilter)
	case id == hitSystemToolsHistory5:
		tools.historyRange = systemToolHistoryFiveMinutes
	case id == hitSystemToolsHistoryHour:
		tools.historyRange = systemToolHistoryHour
	case id == hitSystemToolsHistoryDay:
		tools.historyRange = systemToolHistoryDay
	case id == hitSystemToolsHistoryWeek:
		tools.historyRange = systemToolHistoryWeek
	case id == hitSystemToolsStartupOpenDir:
		if err := systemtools.OpenStartupFolder(); err != nil {
			tools.startupActionErr = err.Error()
		} else {
			tools.startupActionErr = ""
		}
	case id == hitSystemToolsRefresh:
		if !tools.jobRunning {
			tools.last[tools.tab] = time.Time{}
			if tools.tab != systemToolFileLocks {
				state.startSystemToolScan(tools.tab)
			}
		}
	case id == hitSystemToolsViewApplications:
		state.setSystemToolProcessView(systemToolViewApplications)
	case id == hitSystemToolsViewTree:
		state.setSystemToolProcessView(systemToolViewTree)
	case id == hitSystemToolsViewList:
		state.setSystemToolProcessView(systemToolViewList)
	case id == hitSystemToolsHideSystem:
		tools.hideSystem = !tools.hideSystem
		state.rebuildSystemToolProcessRows()
		state.save()
	case id == hitSystemToolsRefreshInterval:
		state.cycleSystemToolRefreshInterval()
	case id == hitSystemToolsSortName:
		state.selectSystemToolProcessSort(systemToolSortName)
	case id == hitSystemToolsSortPID:
		state.selectSystemToolProcessSort(systemToolSortPID)
	case id == hitSystemToolsSortCPU:
		state.selectSystemToolProcessSort(systemToolSortCPU)
	case id == hitSystemToolsSortMemory:
		state.selectSystemToolProcessSort(systemToolSortMemory)
	case id == hitSystemToolsSortRead:
		state.selectSystemToolProcessSort(systemToolSortRead)
	case id == hitSystemToolsSortWrite:
		state.selectSystemToolProcessSort(systemToolSortWrite)
	case id == hitSystemToolsKill:
		if _, ok := state.selectedSystemToolProcess(); ok {
			tools.confirmKill = tools.selectedPID
			tools.killTree = true
		}
	case id == hitSystemToolsKillConfirm:
		if err := state.killSelectedSystemToolProcess(); err != nil {
			state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
		}
	case id == hitSystemToolsKillCancel:
		tools.confirmKill = 0
		tools.killTree = false
	case id == hitSystemToolsChooseFile:
		state.systemToolsFileLockZone()
	case id.Scope() == hitSystemToolsProcessRow:
		index := item(id)
		if index >= 0 && index < len(tools.processRows) {
			row := tools.processRows[index]
			if row.kind == systemToolProcessGroup {
				tools.collapsedGroups[row.group] = !tools.collapsedGroups[row.group]
				state.rebuildSystemToolProcessRows()
				break
			}
			state.selectSystemToolProcess(index)
			if row.children > 0 {
				tools.expandedProcesses[row.process.PID] = !tools.expandedProcesses[row.process.PID]
				state.rebuildSystemToolProcessRows()
			}
		}
	case id.Scope() == hitSystemToolsConnectionRow:
		state.selectSystemToolConnection(item(id))
	case id.Scope() == hitSystemToolsServiceRow:
		index := item(id)
		if index >= 0 && index < len(tools.serviceRows) {
			tools.selectedService = index
			tools.servicePicked = true
			tools.serviceActionErr = ""
			tools.serviceList.Select(index)
		}
	case id == hitSystemToolsServiceStart:
		if service, ok := state.selectedSystemToolService(); ok {
			state.startSystemToolServiceAction("start", service.Name, "")
		}
	case id == hitSystemToolsServiceStop:
		if service, ok := state.selectedSystemToolService(); ok {
			state.startSystemToolServiceAction("stop", service.Name, "")
		}
	case id == hitSystemToolsServiceRestart:
		if service, ok := state.selectedSystemToolService(); ok {
			state.startSystemToolServiceAction("restart", service.Name, "")
		}
	case id == hitSystemToolsServiceAuto:
		if service, ok := state.selectedSystemToolService(); ok {
			state.startSystemToolServiceAction("config", service.Name, "auto")
		}
	case id == hitSystemToolsServiceManual:
		if service, ok := state.selectedSystemToolService(); ok {
			state.startSystemToolServiceAction("config", service.Name, "manual")
		}
	case id == hitSystemToolsServiceDisabled:
		if service, ok := state.selectedSystemToolService(); ok {
			state.startSystemToolServiceAction("config", service.Name, "disabled")
		}
	case id.Scope() == hitSystemToolsStartupRow:
		index := item(id)
		if index >= 0 && index < len(tools.startupRows) {
			tools.selectedStartup = index
			tools.startupPicked = true
			tools.startupActionErr = ""
			tools.startupList.Select(index)
		}
	case id == hitSystemToolsStartupOpen:
		if startup, ok := state.selectedSystemToolStartup(); ok {
			if err := systemtools.OpenStartupItem(startup); err != nil {
				tools.startupActionErr = fmt.Sprintf("%s: %v", state.messages.SystemToolsActionFailed, err)
			} else {
				tools.startupActionErr = ""
			}
		}
	case id == hitSystemToolsStartupEnable || id == hitSystemToolsStartupDisable:
		if startup, ok := state.selectedSystemToolStartup(); ok {
			enable := id == hitSystemToolsStartupEnable
			if err := systemtools.SetStartupEnabled(startup, enable); err != nil {
				if err == systemtools.ErrStartupAccessDenied {
					message := state.messages.SystemToolsAdminRequired
					if systemtools.IsElevated() {
						message = state.messages.SystemToolsStartupProtected
					}
					tools.startupActionErr = fmt.Sprintf("%s: %s", state.messages.SystemToolsActionFailed, message)
				} else {
					tools.startupActionErr = fmt.Sprintf("%s: %v", state.messages.SystemToolsActionFailed, err)
				}
			} else {
				tools.startupActionErr = ""
				tools.last[systemToolStartup] = time.Time{}
				if !tools.jobRunning {
					state.startSystemToolScan(systemToolStartup)
				}
			}
		}
	case id.Scope() == hitSystemToolsLockerKill:
		index := item(id)
		if index >= 0 && index < len(tools.lockReport.Lockers) {
			pid := tools.lockReport.Lockers[index].PID
			if _, err := systemtools.KillTree(pid); err != nil {
				state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
			} else if len(tools.lockPaths) > 0 {
				state.startSystemToolFileLockQuery(tools.lockPaths)
			}
		}
	default:
		return false
	}
	return true
}

func (state *State) setSystemToolServiceFilter(filter systemToolServiceFilter) {
	tools := &state.systemTools
	if tools.serviceFilter == filter {
		return
	}
	tools.serviceFilter = filter
	tools.servicePicked = false
	tools.selectedService = 0
	tools.serviceList.Select(0)
	tools.serviceRows = nil
}

func (state *State) startSystemToolServiceAction(kind, name, mode string) {
	tools := &state.systemTools
	if tools.serviceBusy != "" {
		return
	}
	if tools.serviceResults == nil {
		tools.serviceResults = make(chan string, 1)
	}
	tools.serviceBusy = name
	tools.serviceActionErr = ""
	invalidate := state.options.Invalidate
	results := tools.serviceResults
	failed := state.messages.SystemToolsActionFailed
	adminMessage := state.messages.SystemToolsAdminRequired
	if systemtools.IsElevated() {
		adminMessage = state.messages.SystemToolsServiceProtected
	}
	go func() {
		var err error
		switch kind {
		case "start":
			err = systemtools.StartService(name)
		case "stop":
			err = systemtools.StopService(name)
		case "restart":
			err = systemtools.RestartService(name)
		case "config":
			err = systemtools.SetServiceStart(name, mode)
		}
		message := ""
		if err != nil {
			if err == systemtools.ErrServiceAccessDenied {
				message = fmt.Sprintf("%s: %s", failed, adminMessage)
			} else {
				message = fmt.Sprintf("%s: %v", failed, err)
			}
		}
		select {
		case results <- message:
		default:
		}
		if invalidate != nil {
			invalidate()
		}
	}()
}

func (state *State) setSystemToolProcessView(view systemToolProcessView) {
	state.systemTools.processView = view
	// The first visit to the tree opens its roots: a process tree whose only
	// visible row is the System root does not tell anyone anything. Children
	// stay folded until the person opens them, and a later visit keeps whatever
	// folding the person chose.
	if view == systemToolViewTree && !state.systemTools.treeExpanded {
		tools := &state.systemTools
		if tools.expandedProcesses == nil {
			tools.expandedProcesses = map[uint32]bool{}
		}
		for _, root := range tools.processTreeRoots {
			if len(tools.processNodes[root].treeChildren) == 0 {
				continue
			}
			tools.expandedProcesses[tools.processNodes[root].process.PID] = true
		}
		tools.treeExpanded = true
	}
	state.rebuildSystemToolProcessRows()
	state.save()
}

func (state *State) selectSystemToolProcessSort(key systemToolProcessSort) {
	tools := &state.systemTools
	if tools.processSort == key {
		tools.processSortDesc = !tools.processSortDesc
	} else {
		tools.processSort = key
		tools.processSortDesc = false
	}
	state.rebuildSystemToolProcessRows()
}

func (state *State) cycleSystemToolRefreshInterval() {
	tools := &state.systemTools
	seconds := systemToolRefreshSeconds(state.systemToolRefreshInterval())
	next := 1
	switch seconds {
	case 1:
		next = 2
	case 2:
		next = 5
	case 5:
		next = 10
	default:
		next = 1
	}
	tools.refreshInterval = time.Duration(next) * time.Second
	tools.last[tools.tab] = time.Time{}
	state.save()
	if tools.tab != systemToolFileLocks && !tools.jobRunning {
		state.startSystemToolScan(tools.tab)
	}
	if invalidate := state.options.Invalidate; invalidate != nil {
		invalidate()
	}
}

func (state *State) systemToolsFileLockZone() {
	paths, err := state.options.OpenFiles(app.OpenFileOptions{Title: state.messages.SystemToolsChooseFile})
	if err != nil || len(paths) == 0 {
		return
	}
	state.startSystemToolFileLockQuery(paths)
}

func (state *State) startSystemToolFileLockQuery(paths []string) {
	tools := &state.systemTools
	if len(paths) == 0 {
		return
	}
	if tools.lockResults == nil {
		tools.lockResults = make(chan systemToolLockSnapshot, 1)
	}
	// A superseded lookup's answer is useless; make room so the new one is not
	// dropped behind it.
	for {
		select {
		case <-tools.lockResults:
		default:
			goto ready
		}
	}
ready:
	tools.lockGeneration++
	generation := tools.lockGeneration
	tools.lockRunning = true
	tools.lockError = ""
	results := tools.lockResults
	queryPaths := append([]string(nil), paths...)
	invalidate := state.options.Invalidate
	go func() {
		report, err := systemtools.FindLockers(queryPaths)
		select {
		case results <- systemToolLockSnapshot{generation: generation, paths: queryPaths, report: report, err: err}:
		default:
		}
		if invalidate != nil {
			invalidate()
		}
	}()
}

func (state *State) applySystemToolLockSnapshot(snapshot systemToolLockSnapshot) {
	tools := &state.systemTools
	if snapshot.generation < tools.lockGeneration {
		return
	}
	tools.lockRunning = false
	tools.lockPaths = snapshot.paths
	if snapshot.err != nil {
		tools.lockError = snapshot.err.Error()
		tools.lockReport = systemtools.LockReport{}
		return
	}
	tools.lockError = ""
	tools.lockReport = snapshot.report
}

func (state *State) systemToolsDroppedFiles() {
	tools := &state.systemTools
	_, paths := tools.drop.Dropped()
	if len(paths) == 0 {
		return
	}
	state.startSystemToolFileLockQuery(paths)
}

// killSelectedSystemToolProcess ends the selected process and its children. The
// confirmation strip is what calls this; the button only raises it.
func (state *State) killSelectedSystemToolProcess() error {
	process, ok := state.selectedSystemToolProcess()
	tools := &state.systemTools
	tree := tools.killTree
	tools.confirmKill = 0
	tools.killTree = false
	tools.processMenu = false
	tools.processMenuPID = 0
	if !ok {
		return nil
	}
	ended := 0
	var err error
	if tree {
		ended, err = systemtools.KillTree(process.PID)
	} else {
		ended, err = systemtools.KillProcess(process.PID)
	}
	if ended > 0 {
		state.status = fmt.Sprintf(state.messages.SystemToolsKillDoneFmt, ended)
	}
	state.systemTools.selectedPID = 0
	state.systemTools.last[systemToolProcesses] = time.Time{}
	return err
}
