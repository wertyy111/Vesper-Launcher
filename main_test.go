package main

import "testing"

func TestParseLaunchFlags(t *testing.T) {
	splash, skip, readyURL := parseLaunchFlags(nil)
	if !splash || skip || readyURL != "" {
		t.Fatalf("default args: got splash=%v skip=%v readyURL=%q", splash, skip, readyURL)
	}

	splash, skip, readyURL = parseLaunchFlags([]string{"--launch-main", "--splash-ready-url=http://127.0.0.1:43210/ready"})
	if splash || skip || readyURL != "http://127.0.0.1:43210/ready" {
		t.Fatalf("--launch-main: got splash=%v skip=%v readyURL=%q", splash, skip, readyURL)
	}

	splash, skip, readyURL = parseLaunchFlags([]string{"--launch-main", "--skip-update-check"})
	if splash || !skip || readyURL != "" {
		t.Fatalf("--skip-update-check: got splash=%v skip=%v readyURL=%q", splash, skip, readyURL)
	}
}
