package game

const (
	runwayDirectionLaunch   = "launch"
	runwayDirectionRecovery = "recovery"
)

func syncRunwayOpsRemaining(airfield *Airfield) {
	if airfield == nil {
		return
	}
	total := 0
	for _, runway := range airfield.RunwayOperations {
		total += max(0, runway.Remaining)
	}
	airfield.OpsRemaining = total
}

func resetRunwayOperations(airfield *Airfield) {
	if airfield == nil {
		return
	}
	available := RunwaysAvailable(airfield.Strength, airfield.Runways)
	blocked := airfield.OpsRemaining < 0
	airfield.RunwayOperations = make([]RunwayOperation, available)
	for index := range airfield.RunwayOperations {
		airfield.RunwayOperations[index].Remaining = runwaySortiesPerTurn
		if blocked {
			airfield.RunwayOperations[index].Remaining = 0
		}
	}
	syncRunwayOpsRemaining(airfield)
}

func ensureRunwayOperations(airfield *Airfield) {
	if airfield == nil {
		return
	}
	available := RunwaysAvailable(airfield.Strength, airfield.Runways)
	if len(airfield.RunwayOperations) == available {
		return
	}
	previous := airfield.RunwayOperations
	legacyRemaining := max(0, airfield.OpsRemaining)
	if previous == nil && airfield.OpsRemaining == 0 {
		// 旧状态没有逐跑道记录时，0 通常只是尚未初始化；新状态耗尽后会有非空记录。
		legacyRemaining = available * runwaySortiesPerTurn
	}
	airfield.RunwayOperations = make([]RunwayOperation, available)
	for index := range airfield.RunwayOperations {
		if index < len(previous) {
			airfield.RunwayOperations[index] = previous[index]
			continue
		}
		if len(previous) > 0 {
			airfield.RunwayOperations[index].Remaining = runwaySortiesPerTurn
			continue
		}
		airfield.RunwayOperations[index].Remaining = min(runwaySortiesPerTurn, legacyRemaining)
		legacyRemaining -= airfield.RunwayOperations[index].Remaining
	}
	syncRunwayOpsRemaining(airfield)
}

func useRunwayOperation(airfield *Airfield, direction string) bool {
	if airfield == nil || RunwaysAvailable(airfield.Strength, airfield.Runways) == 0 {
		return false
	}
	ensureRunwayOperations(airfield)
	for index := range airfield.RunwayOperations {
		runway := &airfield.RunwayOperations[index]
		if runway.Remaining <= 0 || (runway.Direction != "" && runway.Direction != direction) {
			continue
		}
		runway.Direction = direction
		runway.Remaining--
		syncRunwayOpsRemaining(airfield)
		return true
	}
	syncRunwayOpsRemaining(airfield)
	return false
}
