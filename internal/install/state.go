package install

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const stateFileName = ".installed.json"

type State struct {
	PackVersion      int               `json:"packVersion"`
	Files            map[string]string `json:"files"`
	ServerAddress    string            `json:"serverAddress"`
	FirstInstallDone bool              `json:"firstInstallDone"`
	OverridesSHA512  string            `json:"overridesSha512,omitempty"`
}

func LoadState(p Paths) (State, error) {
	empty := State{Files: map[string]string{}}
	data, err := os.ReadFile(filepath.Join(p.PackDir, stateFileName))
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return empty, err
	}
	if s.Files == nil {
		s.Files = map[string]string{}
	}
	return s, nil
}

func SaveState(p Paths, s State) error {
	if err := os.MkdirAll(p.PackDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dest := filepath.Join(p.PackDir, stateFileName)
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
