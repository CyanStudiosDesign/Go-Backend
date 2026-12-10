package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeInfoDoesNotBootstrap(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "must-not-be-created")
	t.Setenv("GB_DATA_DIR", dataDir)
	args, stdout := os.Args, os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Args, os.Stdout = args, stdout; r.Close(); w.Close() })
	os.Args, os.Stdout = []string{"cyan-setup", "--runtime-info"}, w
	if err := run(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	var info struct {
		UpgradeProtocol int    `json:"upgradeProtocol"`
		ConfigVersion   int    `json:"configVersion"`
		PostgresMajor   string `json:"postgresMajor"`
	}
	if err := json.NewDecoder(r).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.UpgradeProtocol != 1 || info.ConfigVersion != 1 || info.PostgresMajor == "" {
		t.Fatal("missing runtime compatibility metadata")
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatal("runtime-info must not create persistent state")
	}
}
