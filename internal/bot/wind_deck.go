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

// carrierDeckPenalty 估算舰队本回合停在 coord 后航母相对真实甲板长度的作业损失，换算成评分：
// 顺风和停船扣减有惩罚。逆风的 +1 在航时其实已被甲板长度封顶（规则书 5.4），这里仍按 +1 计入，
// 等于给逆风朝向留一份奖励——接下来一旦停船，逆风能抵消一部分扣减；Bot 靠它才会主动去抢逆风朝向，
// 拿掉会连带改变航母走位。停在原地时按剩余操作点估算下一回合的停船扣减。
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
