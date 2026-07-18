package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"git.zabbix.com/ap/plugin-support/zbxerr"
)

type PoolResources struct {
	CPUPercent          float64 `json:"cpu percent"`
	MemoryRSS           uint64  `json:"memory rss"`
	MemoryPercent       float64 `json:"memory percent"`
	MemoryCode          uint64  `json:"memory code"`
	MemoryData          uint64  `json:"memory data"`
	MemoryStack         uint64  `json:"memory stack"`
	MemoryCodeDataStack uint64  `json:"memory code data stack"`
	MemoryVSize         uint64  `json:"memory vsize"`
	MemoryHWM           uint64  `json:"memory hwm"`
	ProcessCount        int     `json:"process count"`
	PHPVersion          string  `json:"php version,omitempty"`
}

type cpuSample struct {
	process uint64
	total   uint64
}

type resourceCollector struct {
	mu       sync.Mutex
	samples  map[string]cpuSample
	versions map[string]string
}

type fullStatus struct {
	Processes []struct {
		PID int `json:"pid"`
	} `json:"processes"`
}

func (c *resourceCollector) collect(pool *Pool, timeout int) (*PoolResources, error) {
	if runtime.GOOS != "linux" {
		return nil, errors.New("pool resource metrics are supported only on Linux")
	}

	raw, responseVersion, err := pool.getFullStatusWithVersion(timeout)
	if err != nil {
		return nil, err
	}
	var status fullStatus
	if err := json.Unmarshal([]byte(raw), &status); err != nil {
		return nil, zbxerr.ErrorCannotUnmarshalJSON.Wrap(err)
	}
	if len(status.Processes) == 0 {
		return nil, errors.New("PHP-FPM full status returned no worker processes")
	}

	result := &PoolResources{}
	var processTicks uint64
	var executable string
	for _, process := range status.Processes {
		metrics, ticks, err := readProcessMetrics(process.PID)
		if err != nil {
			continue // A worker may exit between the status response and /proc reads.
		}
		result.MemoryRSS += metrics.MemoryRSS
		result.MemoryCode += metrics.MemoryCode
		result.MemoryData += metrics.MemoryData
		result.MemoryStack += metrics.MemoryStack
		result.MemoryVSize += metrics.MemoryVSize
		result.MemoryHWM += metrics.MemoryHWM
		result.ProcessCount++
		processTicks += ticks
		if executable == "" {
			executable, _ = os.Readlink(fmt.Sprintf("/proc/%d/exe", process.PID))
		}
	}
	if result.ProcessCount == 0 {
		return nil, errors.New("cannot read /proc data for any PHP-FPM worker")
	}

	result.MemoryCodeDataStack = result.MemoryCode + result.MemoryData + result.MemoryStack
	if totalMemory, err := readMemTotal(); err == nil && totalMemory > 0 {
		result.MemoryPercent = float64(result.MemoryRSS) / float64(totalMemory) * 100
	}
	totalTicks, err := readTotalCPUTicks()
	if err != nil {
		return nil, err
	}
	result.CPUPercent = c.cpuPercent(pool.ID, processTicks, totalTicks)
	result.PHPVersion = c.phpVersion(executable)
	if result.PHPVersion == "" {
		result.PHPVersion = responseVersion
	}

	return result, nil
}

func (c *resourceCollector) cpuPercent(id string, processTicks, totalTicks uint64) float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.samples == nil {
		c.samples = make(map[string]cpuSample)
	}
	previous, ok := c.samples[id]
	c.samples[id] = cpuSample{process: processTicks, total: totalTicks}
	if !ok || processTicks < previous.process || totalTicks <= previous.total {
		return 0
	}

	return float64(processTicks-previous.process) / float64(totalTicks-previous.total) * float64(runtime.NumCPU()) * 100
}

func (c *resourceCollector) phpVersion(executable string) string {
	if executable == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.versions == nil {
		c.versions = make(map[string]string)
	}
	if version, ok := c.versions[executable]; ok {
		return version
	}
	output, err := exec.Command(executable, "-v").CombinedOutput()
	if err != nil {
		c.versions[executable] = ""
		return ""
	}
	fields := strings.Fields(string(output))
	for i := range fields {
		if fields[i] == "PHP" && i+1 < len(fields) {
			c.versions[executable] = strings.TrimSpace(fields[i+1])
			return c.versions[executable]
		}
	}
	c.versions[executable] = ""
	return ""
}

func readProcessMetrics(pid int) (PoolResources, uint64, error) {
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return PoolResources{}, 0, err
	}
	values := parseProcStatus(string(status))
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return PoolResources{}, 0, err
	}
	ticks, err := parseProcessCPUTicks(string(stat))
	if err != nil {
		return PoolResources{}, 0, err
	}

	return PoolResources{
		MemoryRSS:   values["VmRSS"],
		MemoryCode:  values["VmExe"],
		MemoryData:  values["VmData"],
		MemoryStack: values["VmStk"],
		MemoryVSize: values["VmSize"],
		MemoryHWM:   values["VmHWM"],
	}, ticks, nil
}

func parseProcStatus(input string) map[string]uint64 {
	result := make(map[string]uint64)
	for _, line := range strings.Split(input, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		if key != "VmRSS" && key != "VmExe" && key != "VmData" && key != "VmStk" && key != "VmSize" && key != "VmHWM" {
			continue
		}
		value, err := strconv.ParseUint(fields[1], 10, 64)
		if err == nil {
			result[key] = value * 1024 // Linux reports these fields in KiB.
		}
	}
	return result
}

func parseProcessCPUTicks(input string) (uint64, error) {
	end := strings.LastIndex(input, ")")
	if end == -1 || end+2 >= len(input) {
		return 0, errors.New("invalid /proc PID stat format")
	}
	fields := strings.Fields(input[end+2:])
	if len(fields) < 13 { // fields starts at the kernel's field 3 (state).
		return 0, errors.New("incomplete /proc PID stat")
	}
	user, err := strconv.ParseUint(fields[11], 10, 64)
	if err != nil {
		return 0, err
	}
	system, err := strconv.ParseUint(fields[12], 10, 64)
	if err != nil {
		return 0, err
	}
	return user + system, nil
}

func readTotalCPUTicks() (uint64, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, err
	}
	line := strings.SplitN(string(data), "\n", 2)[0]
	fields := strings.Fields(line)
	if len(fields) < 2 || fields[0] != "cpu" {
		return 0, errors.New("invalid /proc/stat")
	}
	var total uint64
	for _, field := range fields[1:] {
		value, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return 0, err
		}
		total += value
	}
	return total, nil
}

func readMemTotal() (uint64, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "MemTotal:" {
			value, err := strconv.ParseUint(fields[1], 10, 64)
			return value * 1024, err
		}
	}
	return 0, errors.New("MemTotal not found in /proc/meminfo")
}
