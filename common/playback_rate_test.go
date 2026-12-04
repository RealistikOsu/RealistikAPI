package common

import "testing"

func TestPlaybackRate(t *testing.T) {
	tests := []struct {
		name string
		mods int
		list string
		want float32
	}{
		{"no mods", 0, "", 1},
		{"double time", 64, "", 1.5},
		{"nightcore", 576, "", 1.5},
		{"half time", 256, "", 0.75},
		{"custom speed", 64, `[{"acronym":"CL"},{"acronym":"DT","settings":{"speed_change":1.25}}]`, 1.25},
		{"custom speed without the bit", 0, `[{"acronym":"HT","settings":{"speed_change":0.5}}]`, 0.5},
		{"list without a speed", 64, `[{"acronym":"DT"},{"acronym":"MR","settings":{"reflection":"0"}}]`, 1.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var list []byte
			if tt.list != "" {
				list = []byte(tt.list)
			}
			if got := PlaybackRate(tt.mods, list); got != tt.want {
				t.Errorf("PlaybackRate() = %v, want %v", got, tt.want)
			}
		})
	}
}
