package game

import "fmt"

type ScenarioAircraftGroup struct {
	DefinitionID string `json:"definition_id"`
	Model        string `json:"model"`
	Kind         string `json:"kind"`
	KindLabel    string `json:"kind_label"`
	Skill        string `json:"skill"`
	SkillLabel   string `json:"skill_label"`
	Count        int    `json:"count"`
}

type ScenarioShipComposition struct {
	ID            string                  `json:"id"`
	Name          string                  `json:"name"`
	Type          string                  `json:"type"`
	Class         string                  `json:"class,omitempty"`
	AircraftCount int                     `json:"aircraft_count"`
	Aircraft      []ScenarioAircraftGroup `json:"aircraft"`
}

type ScenarioFleetComposition struct {
	ID            string                    `json:"id"`
	Name          string                    `json:"name"`
	Reserve       bool                      `json:"reserve"`
	ShipCount     int                       `json:"ship_count"`
	AircraftCount int                       `json:"aircraft_count"`
	ShipTypes     map[string]int            `json:"ship_types"`
	Ships         []ScenarioShipComposition `json:"ships"`
}

type ScenarioAirfieldComposition struct {
	ID       string                  `json:"id"`
	Name     string                  `json:"name"`
	Type     AirfieldType            `json:"type"`
	Aircraft []ScenarioAircraftGroup `json:"aircraft"`
}

type ScenarioSubmarineComposition struct {
	Name         string `json:"name"`
	Count        int    `json:"count"`
	ReserveCount int    `json:"reserve_count"`
}

type ScenarioFactionComposition struct {
	Faction       string                         `json:"faction"`
	ShipCount     int                            `json:"ship_count"`
	AircraftCount int                            `json:"aircraft_count"`
	ShipTypes     map[string]int                 `json:"ship_types"`
	Fleets        []ScenarioFleetComposition     `json:"fleets"`
	Airfields     []ScenarioAirfieldComposition  `json:"airfields"`
	Submarines    []ScenarioSubmarineComposition `json:"submarines"`
}

func BuildScenarioOrderOfBattle(scenario ScenarioDefinition, catalog UnitCatalog) (map[string]*ScenarioFactionComposition, error) {
	ships, err := indexUnitDefinitions(catalog)
	if err != nil {
		return nil, err
	}
	aircraft, err := indexAircraftDefinitions(catalog)
	if err != nil {
		return nil, err
	}
	result := map[string]*ScenarioFactionComposition{}
	fleetIndices := map[string]int{}
	shipIndices := map[string]int{}
	shipFleetIndices := map[string]int{}
	for _, faction := range []string{"A", "B"} {
		result[faction] = &ScenarioFactionComposition{
			Faction: faction, ShipTypes: map[string]int{}, Fleets: []ScenarioFleetComposition{},
			Airfields: []ScenarioAirfieldComposition{}, Submarines: []ScenarioSubmarineComposition{},
		}
	}
	for _, deployment := range scenario.Deployments {
		faction := result[deployment.Faction]
		if faction == nil {
			return nil, fmt.Errorf("部署%s阵营无效", deployment.ID)
		}
		lookupID := deployment.Unit
		if deployment.Ship != "" {
			lookupID = deployment.Ship
		}
		definition, found := ships.lookup(deployment.Faction, lookupID)
		if !found {
			return nil, fmt.Errorf("单位定义不存在：%s", lookupID)
		}
		fleetID := deployment.FleetID
		if fleetID == "" {
			fleetID = deployment.ID
		}
		fleetKey := deployment.Faction + "\x00" + fleetID
		fleetIndex, found := fleetIndices[fleetKey]
		if !found {
			fleetName := deployment.FleetName
			if fleetName == "" {
				fleetName = fleetID
			}
			fleetIndex = len(faction.Fleets)
			fleetIndices[fleetKey] = fleetIndex
			faction.Fleets = append(faction.Fleets, ScenarioFleetComposition{
				ID: fleetID, Name: fleetName, Reserve: deployment.Reserve,
				ShipTypes: map[string]int{}, Ships: []ScenarioShipComposition{},
			})
		}
		fleet := &faction.Fleets[fleetIndex]
		shipName := deployment.Name
		if shipName == "" {
			shipName = definition.Name
		}
		shipKey := deployment.Faction + "\x00" + deployment.ID
		shipIndices[shipKey] = len(fleet.Ships)
		shipFleetIndices[shipKey] = fleetIndex
		fleet.Ships = append(fleet.Ships, ScenarioShipComposition{
			ID: deployment.ID, Name: shipName, Type: definition.Type, Class: definition.Card.Class,
			Aircraft: []ScenarioAircraftGroup{},
		})
		fleet.ShipCount++
		fleet.ShipTypes[definition.Type]++
		faction.ShipCount++
		faction.ShipTypes[definition.Type]++
	}
	for _, deployment := range scenario.AirDeployments {
		factionKey := ""
		for faction := range result {
			if _, found := shipIndices[faction+"\x00"+deployment.Carrier]; found {
				factionKey = faction
				break
			}
		}
		if factionKey == "" {
			return nil, fmt.Errorf("舰载机%s的母舰不存在：%s", deployment.ID, deployment.Carrier)
		}
		faction := result[factionKey]
		shipKey := factionKey + "\x00" + deployment.Carrier
		fleet := &faction.Fleets[shipFleetIndices[shipKey]]
		ship := &fleet.Ships[shipIndices[shipKey]]
		definition, found := aircraft.lookup(factionKey, deployment.Unit)
		if !found {
			return nil, fmt.Errorf("航空单位定义不存在：%s", deployment.Unit)
		}
		skill := elitePilotSkill(State{Year: scenario.Year, Doctrines: scenario.Doctrines}, factionKey, deployment.Skill)
		addScenarioAircraftGroup(&ship.Aircraft, definition, skill)
		ship.AircraftCount++
		fleet.AircraftCount++
		faction.AircraftCount++
	}
	for _, airfield := range scenario.Airfields {
		faction := result[airfield.Faction]
		if faction == nil {
			return nil, fmt.Errorf("机场%s阵营无效", airfield.ID)
		}
		view := ScenarioAirfieldComposition{ID: airfield.ID, Name: airfield.Name, Type: airfield.Type, Aircraft: []ScenarioAircraftGroup{}}
		for _, aircraftID := range airfield.Aircraft {
			definition, found := aircraft.resolve(airfield.Faction, aircraftID)
			if !found {
				return nil, fmt.Errorf("地面航空单位定义不存在：%s", aircraftID)
			}
			skill := elitePilotSkill(State{Year: scenario.Year, Doctrines: scenario.Doctrines}, airfield.Faction, pilotSkillFromID(aircraftID))
			addScenarioAircraftGroup(&view.Aircraft, definition, skill)
			faction.AircraftCount++
		}
		faction.Airfields = append(faction.Airfields, view)
	}
	for _, submarine := range scenario.Submarines {
		faction := result[submarine.Faction]
		if faction == nil {
			return nil, fmt.Errorf("潜艇%s阵营无效", submarine.Name)
		}
		faction.Submarines = append(faction.Submarines, ScenarioSubmarineComposition{
			Name: submarine.Name, Count: submarine.Count, ReserveCount: submarineReserveCount,
		})
	}
	return result, nil
}

func addScenarioAircraftGroup(groups *[]ScenarioAircraftGroup, definition AircraftDefinition, skill string) {
	for index := range *groups {
		group := &(*groups)[index]
		if group.DefinitionID == definition.ID && group.Skill == skill {
			group.Count++
			return
		}
	}
	*groups = append(*groups, ScenarioAircraftGroup{
		DefinitionID: definition.ID, Model: definition.Model, Kind: definition.Kind,
		KindLabel: aircraftKindLabel(definition.Kind), Skill: skill, SkillLabel: PilotSkillLabel(skill), Count: 1,
	})
}
