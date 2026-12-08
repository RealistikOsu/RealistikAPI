package common

import (
	"bytes"
	"encoding/json"
)

// PlaybackRate is the speed a score was played at. Only its mod list can set it apart from what the mod bits mean.
func PlaybackRate(mods int, modsJSON []byte) float32 {
	var list []struct {
		Acronym  string         `json:"acronym"`
		Settings map[string]any `json:"settings"`
	}
	// Only a changed speed needs the list decoded, and most scores have none.
	if bytes.Contains(modsJSON, []byte(`"speed_change"`)) {
		_ = json.Unmarshal(modsJSON, &list)
	}

	for _, mod := range list {
		switch mod.Acronym {
		case "DT", "NC", "HT", "DC":
			if rate, ok := mod.Settings["speed_change"].(float64); ok {
				return float32(rate)
			}
		}
	}

	switch {
	case mods&(1<<6) != 0:
		return 1.5
	case mods&(1<<8) != 0:
		return 0.75
	}
	return 1
}
