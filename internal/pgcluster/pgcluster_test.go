package pgcluster

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExistingDataCannotBeReinitializedOnVersionMismatch(t *testing.T) {
	root := t.TempDir()
	sentinel := filepath.Join(root, "important-data")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateExistingData(root); err == nil {
		t.Fatal("nonempty unversioned directory accepted")
	}
	if err := os.WriteFile(filepath.Join(root, "PG_VERSION"), []byte("17"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateExistingData(root); err == nil {
		t.Fatal("incompatible data accepted")
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "keep" {
		t.Fatal("existing data changed")
	}
	if err := os.WriteFile(filepath.Join(root, "PG_VERSION"), []byte("18"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateExistingData(root); err != nil {
		t.Fatal(err)
	}
}
