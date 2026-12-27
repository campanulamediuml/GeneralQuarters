package game

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type AircraftLoadoutStats struct {
	ID         Loadout `json:"id"`
	Label      string  `json:"label"`
	Range      int     `json:"range"`
	AirCombat  int     `json:"air_combat"`
	AntiShip   int     `json:"anti_ship"`
	AntiGround int     `json:"anti_ground"`
}

type AircraftCatalogEntry struct {
	Key                string                 `json:"key"`
	ID                 string                 `json:"id"`
	Faction            string                 `json:"faction"`
	Name               string                 `json:"name"`
	Model              string                 `json:"model"`
	Kind               string                 `json:"kind"`
	KindLabel          string                 `json:"kind_label"`
	Strength           int                    `json:"strength"`
	BaseRange          int                    `json:"base_range"`
	AirCombat          int                    `json:"air_combat"`
	AntiShip           int                    `json:"anti_ship"`
	AntiGround         int                    `json:"anti_ground"`
	Seaplane           bool                   `json:"seaplane"`
	AirfieldOnly       bool                   `json:"airfield_only"`
	HighAltitudeBomber bool                   `json:"high_altitude_bomber"`
	CruiseKts          int                    `json:"cruise_kts"`
	ScenarioIDs        []string               `json:"scenario_ids"`
	Loadouts           []AircraftLoadoutStats `json:"loadouts"`
}

func LoadAircraftCatalog(contentDir string) ([]AircraftCatalogEntry, error) {
	scenarioDir := filepath.Join(contentDir, "scenarios")
	entries, err := os.ReadDir(scenarioDir)
	if err != nil {
		return nil, err
	}
	catalog := []AircraftCatalogEntry{}
	definitionHashes := []string{}
	byDefinition := map[string]int{}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		var scenario struct {
			Units string `json:"units"`
		}
		data, err := os.ReadFile(filepath.Join(scenarioDir, entry.Name(), "scenario.json"))
		if err != nil {
			continue
		}
		if err := json.Unmarshal(data, &scenario); err != nil {
			continue
		}
		unitsID := scenario.Units
		if unitsID == "" {
			unitsID = "sandbox"
		}
		file, err := readUnitCatalogFile(filepath.Join(contentDir, "units", unitsID+".json"))
		if err != nil {
			return nil, err
		}
		if err := applyAircraftDefaults(contentDir, &file); err != nil {
			return nil, err
		}
		for _, definition := range file.Air {
			fingerprint, err := json.Marshal(definition)
			if err != nil {
				return nil, err
			}
			key := string(fingerprint)
			if index, found := byDefinition[key]; found {
				catalog[index].ScenarioIDs = append(catalog[index].ScenarioIDs, entry.Name())
				continue
			}
			loadouts := LoadoutOptionsFor(definition.Kind, definition.Seaplane, definition.AntiGround, definition.AntiShip, definition.BombCapable, definition.TorpedoCapable)
			stats := make([]AircraftLoadoutStats, 0, len(loadouts))
			for _, loadout := range loadouts {
				stats = append(stats, AircraftLoadoutStats{
					ID: loadout, Label: loadout.Label(), Range: SortieBaseRange(definition.Range, loadout),
					AirCombat:  definition.AirCombat,
					AntiShip:   EffectiveAntiShipFor(definition.Kind, loadout, definition.AntiShip, definition.AntiShipTorpedo),
					AntiGround: EffectiveAntiGround(definition.Kind, loadout, definition.AntiGround),
				})
			}
			byDefinition[key] = len(catalog)
			hash := sha256.Sum256(fingerprint)
			definitionHashes = append(definitionHashes, hex.EncodeToString(hash[:]))
			catalog = append(catalog, AircraftCatalogEntry{
				Key: definition.ID, ID: definition.ID, Faction: definition.Faction, Name: definition.Name,
				Model: definition.Model, Kind: definition.Kind, KindLabel: aircraftKindLabel(definition.Kind),
				Strength: definition.Strength, BaseRange: definition.Range, AirCombat: definition.AirCombat,
				AntiShip: definition.AntiShip, AntiGround: definition.AntiGround,
				Seaplane: definition.Seaplane, AirfieldOnly: definition.AirfieldOnly,
				HighAltitudeBomber: definition.HighAltitudeBomber,
				CruiseKts:          resolveCruiseKts(definition.CruiseKts, definition.Seaplane, definition.Biplane),
				ScenarioIDs:        []string{entry.Name()}, Loadouts: stats,
			})
		}
	}
	variantCounts := map[string]int{}
	for _, aircraft := range catalog {
		variantCounts[aircraft.Faction+"\x00"+aircraft.ID]++
	}
	for index := range catalog {
		aircraft := &catalog[index]
		if variantCounts[aircraft.Faction+"\x00"+aircraft.ID] > 1 {
			aircraft.Key += "@" + aircraft.ScenarioIDs[0] + "-" + definitionHashes[index][:8]
		}
	}
	sort.Slice(catalog, func(i, j int) bool {
		if catalog[i].Faction != catalog[j].Faction {
			return catalog[i].Faction < catalog[j].Faction
		}
		if catalog[i].Model != catalog[j].Model {
			return catalog[i].Model < catalog[j].Model
		}
		return catalog[i].Key < catalog[j].Key
	})
	return catalog, nil
}

func aircraftKindLabel(kind string) string {
	labels := map[string]string{
		"fighter": "战斗机", "dive_bomber": "俯冲轰炸机", "torpedo_bomber": "鱼雷轰炸机",
		"recon": "侦察机", "level_bomber": "水平轰炸机", "medium_bomber": "中型轰炸机",
		"heavy_bomber": "重型轰炸机", "strategic_bomber": "战略轰炸机",
	}
	if label := labels[kind]; label != "" {
		return label
	}
	return kind
}
