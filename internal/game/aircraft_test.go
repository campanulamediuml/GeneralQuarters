package game

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAircraftStateJSONStaysFlat(t *testing.T) {
	cases := map[string]any{
		"carrier": &AirUnit{CarrierID: "cv-a", AircraftState: AircraftState{ID: "carrier-plane", Coord: "0203", TaskID: "strike"}},
		"airfield": &AirfieldAirUnit{AirfieldID: "af-a", AircraftState: AircraftState{ID: "ground-plane", Coord: "0203", TaskID: "strike"}},
	}
	for name, aircraft := range cases {
		raw, err := json.Marshal(aircraft)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if strings.Contains(text, "AircraftState") || !strings.Contains(text, `"coord":"0203"`) || !strings.Contains(text, `"task_id":"strike"`) {
			t.Fatalf("%s 公共字段应保持平铺 JSON：%s", name, text)
		}
	}
}
