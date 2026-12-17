package bot

import "generalquarters/internal/game"

// carrierDeckWeight 是等效作业长度每差 1 点在目的地评分里的权重：约等于一个 hex 的战术余量。
const carrierDeckWeight = 8

func windAt(snapshot *Snapshot, coord string) string {
	if snapshot.Wind == nil {
		return ""
	}
	return game.WindDirectionInView(*snapshot.Wind, snapshot.Map.Rows, snapshot.Map.Cols, coord)
}

// carrierDeckPenalty 估算舰队本回合停在 coord 后航母的等效作业长度，相对真实甲板长度的差值换算成评分：
// 逆风有奖励，顺风和停船扣减有惩罚。停在原地时按剩余操作点估算下一回合的停船扣减。
func carrierDeckPenalty(snapshot *Snapshot, fleet game.FleetGroup, coord string) int {
	if snapshot.Wind == nil {
		return 0
	}
	base, stopTurns := 0, 0
	for index := range fleet.Members {
		member := &fleet.Members[index]
		if !game.IsCarrier(member) || member.Deck == nil {
			continue
		}
		if member.Deck.BaseLength > base {
			base = member.Deck.BaseLength
		}
		if member.StopTurns > stopTurns {
			stopTurns = member.StopTurns
		}
	}
	if base == 0 {
		return 0
	}
	heading := fleet.Heading
	if coord != fleet.Coord {
		heading = headingBetween(fleet.Coord, coord)
	}
	if heading == "" {
		heading = "NE"
	}
	length := base + game.WindDeckModifier(windAt(snapshot, coord), heading)
	if coord == fleet.Coord {
		switch {
		case fleet.WindPoints <= 0:
			length -= minInt(stopTurns+2, 2)
		case fleet.WindPoints == 1:
			length--
		}
	}
	if length < 0 {
		length = 0
	}
	return (base - length) * carrierDeckWeight
}
