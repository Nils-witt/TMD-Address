package domain

import (
	"encoding/json"
	"testing"

	"nilswitt.dev/tmd-address/internal/domain/contract"
)

func TestCollector_MissingRequiredSettings(t *testing.T) {
	t.Parallel()

	c := Collector{
		SettingsSchema: []contract.SettingSpec{
			{Key: "a", Required: true},
			{Key: "b", Required: true, Default: json.RawMessage(`"d"`)},
			{Key: "c", Required: true},
			{Key: "d"},
		},
		Settings: map[string]json.RawMessage{"c": json.RawMessage(`"x"`)},
	}

	if got := c.MissingRequiredSettings(); len(got) != 1 || got[0] != "a" {
		t.Errorf("MissingRequiredSettings = %v, want [a]", got)
	}
}
