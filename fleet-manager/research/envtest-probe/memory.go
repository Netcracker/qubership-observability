package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// processRSS is the resident memory of one control-plane process, read from /proc.
type processRSS struct {
	Command string  `json:"command"`
	PID     int     `json:"pid"`
	RSSMiB  float64 `json:"rssMiB"`
	PeakMiB float64 `json:"peakMiB"`
}

// controlPlaneRSS returns the memory of every etcd and kube-apiserver process whose parent
// is this process, which is how envtest starts them. It returns nothing on a system
// without /proc.
func controlPlaneRSS() []processRSS {
	var out []processRSS
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	self := os.Getpid()
	for _, dir := range dirs {
		fields := statusFields(filepath.Join(dir, "status"))
		if fields["PPid"] != strconv.Itoa(self) {
			continue
		}
		name := fields["Name"]
		if name != "etcd" && name != "kube-apiserver" {
			continue
		}
		pid, _ := strconv.Atoi(filepath.Base(dir))
		out = append(out, processRSS{Command: name, PID: pid, RSSMiB: kib(fields["VmRSS"]) / 1024, PeakMiB: kib(fields["VmHWM"]) / 1024})
	}
	return out
}

func statusFields(path string) map[string]string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for line := range strings.Lines(string(data)) {
		if k, v, ok := strings.Cut(line, ":"); ok {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

// kib parses a /proc size such as "123456 kB".
func kib(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSuffix(s, " kB"), 64)
	return v
}
