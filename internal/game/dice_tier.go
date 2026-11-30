package game

import "fmt"

// DiceTier 是七档判定表的位置：正数为优势，负数为劣势，0 为普通单骰。
type DiceTier int

const (
	DiceTier4Disadvantage DiceTier = -3
	DiceTier3Disadvantage DiceTier = -2
	DiceTier2Disadvantage DiceTier = -1
	DiceTierNormal        DiceTier = 0
	DiceTier2Advantage    DiceTier = 1
	DiceTier3Advantage    DiceTier = 2
	DiceTier4Advantage    DiceTier = 3
)

func (tier DiceTier) Clamp() DiceTier {
	if tier < DiceTier4Disadvantage {
		return DiceTier4Disadvantage
	}
	if tier > DiceTier4Advantage {
		return DiceTier4Advantage
	}
	return tier
}

func (tier DiceTier) Shift(delta int) DiceTier {
	return DiceTier(int(tier) + delta).Clamp()
}

func (tier DiceTier) String() string {
	tier = tier.Clamp()
	if tier > 0 {
		return fmt.Sprintf("%d骰优势", int(tier)+1)
	}
	if tier < 0 {
		return fmt.Sprintf("%d骰劣势", int(-tier)+1)
	}
	return "普通"
}

func (tier DiceTier) rollSpec() (dice int, advantage bool) {
	tier = tier.Clamp()
	if tier > 0 {
		return int(tier) + 1, true
	}
	if tier < 0 {
		return int(-tier) + 1, false
	}
	return 1, false
}

// rollDiceTier 按最终档位判定百分比成功率，并记录实际消耗的骰值。
func rollDiceTier(state *State, chance float64, tier DiceTier) (bool, []float64) {
	dice, advantage := tier.rollSpec()
	rolls := make([]float64, 0, dice)
	for range dice {
		roll := probabilityRoll(&state.RNGState)
		rolls = append(rolls, roll)
		hit := roll < chance
		if advantage && hit {
			return true, rolls
		}
		if !advantage && !hit {
			return false, rolls
		}
	}
	return !advantage, rolls
}

// rollD10Tier 用于 DCT：优势取较小骰点，劣势取较大骰点。
func rollD10Tier(state *State, tier DiceTier) int {
	dice, advantage := tier.rollSpec()
	best := d10(state)
	for index := 1; index < dice; index++ {
		roll := d10(state)
		if advantage && roll < best || !advantage && roll > best {
			best = roll
		}
	}
	return best
}
