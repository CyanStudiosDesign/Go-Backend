package db

import (
	"encoding/json"
	"fmt"
)

type ExtensionSetting struct {
	Enabled bool            `json:"enabled"`
	Config  json.RawMessage `json:"config"`
}
type ProjectSettings struct {
	Name        string                      `json:"name"`
	Maintenance bool                        `json:"maintenance_mode"`
	Extensions  map[string]ExtensionSetting `json:"extensions"`
}

func GetProjectSettings() (ProjectSettings, error) {
	var raw []byte
	var s ProjectSettings
	err := db.QueryRow("SELECT value FROM project_settings WHERE id=1").Scan(&raw)
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(raw, &s)
	if s.Name == "" {
		s.Name = "Cyan Backend"
	}
	if s.Extensions == nil {
		s.Extensions = map[string]ExtensionSetting{}
	}
	return s, err
}
func SaveProjectSettings(s ProjectSettings) error {
	if len(s.Name) < 1 || len(s.Name) > 100 || len(s.Extensions) > 100 {
		return ErrInvalid
	}
	for name, extension := range s.Extensions {
		if err := validateIdentifier(name); err != nil {
			return err
		}
		if len(extension.Config) > 65536 || len(extension.Config) == 0 || !json.Valid(extension.Config) {
			return fmt.Errorf("%w: extension config must be JSON", ErrInvalid)
		}
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = db.Exec("UPDATE project_settings SET value=$1 WHERE id=1", string(encoded))
	return err
}
