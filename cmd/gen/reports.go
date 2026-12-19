package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type reports struct {
	packets    map[string]map[string]map[string]protocolID
	registries map[string]registryReport
	blocks     map[string]blockReport
}

type protocolID struct {
	ID int `json:"protocol_id"`
}

type registryReport struct {
	Default    string                `json:"default"`
	Entries    map[string]protocolID `json:"entries"`
	ProtocolID int                   `json:"protocol_id"`
}

type blockReport struct {
	Properties map[string][]string `json:"properties"`
	States     []stateReport       `json:"states"`
}

type stateReport struct {
	ID         int               `json:"id"`
	Default    bool              `json:"default"`
	Properties map[string]string `json:"properties"`
}

func loadReports(dir string) (*reports, error) {
	var r reports
	for name, dst := range map[string]any{
		"packets.json":    &r.packets,
		"registries.json": &r.registries,
		"blocks.json":     &r.blocks,
	} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, dst); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return &r, nil
}
