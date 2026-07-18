package plugin

import (
	"runtime"
	"testing"
)

func TestParseProcStatus(t *testing.T) {
	values := parseProcStatus("VmSize:\t100 kB\nVmRSS:\t40 kB\nVmData:\t20 kB\nVmStk:\t4 kB\nVmExe:\t8 kB\nVmHWM:\t50 kB\n")
	if values["VmRSS"] != 40*1024 || values["VmData"] != 20*1024 || values["VmExe"] != 8*1024 || values["VmStk"] != 4*1024 {
		t.Fatalf("unexpected parsed values: %#v", values)
	}
}

func TestParseProcessCPUTicksWithSpacesInName(t *testing.T) {
	// Fields after the command start at state (field 3); utime/stime are 14/15.
	stat := "123 (php-fpm: pool www) S 1 2 3 4 5 6 7 8 9 10 30 7 0 0"
	ticks, err := parseProcessCPUTicks(stat)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if ticks != 37 {
		t.Fatalf("expected 37 ticks, got %d", ticks)
	}
}

func TestCPUPercent(t *testing.T) {
	collector := resourceCollector{}
	if got := collector.cpuPercent("pool", 100, 1000); got != 0 {
		t.Fatalf("first sample must be zero, got %f", got)
	}
	want := float64(20) / float64(200) * float64(runtime.NumCPU()) * 100
	if got := collector.cpuPercent("pool", 120, 1200); got != want {
		t.Fatalf("expected %f, got %f", want, got)
	}
}
