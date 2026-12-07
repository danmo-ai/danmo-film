package scriptparse

import (
	"fmt"
	"strings"
)

// Shot functions are editorial jobs, not visual styles. They give the parser a
// duration budget so a 60-second episode is not cut into a handful of 15-second
// clips that are expensive to regenerate.
const (
	ShotFunctionEstablishing = "establishing"
	ShotFunctionNarrative    = "narrative"
	ShotFunctionDialogue     = "dialogue"
	ShotFunctionEmotion      = "emotion"
	ShotFunctionAction       = "action"
	ShotFunctionInsert       = "insert"
	ShotFunctionLongTake     = "long_take"
)

func NormalizeShotFunction(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return ShotFunctionNarrative, nil
	case ShotFunctionEstablishing, "establish", "establishing_shot", "wide_establishing":
		return ShotFunctionEstablishing, nil
	case ShotFunctionNarrative, "narrative_shot", "story":
		return ShotFunctionNarrative, nil
	case ShotFunctionDialogue, "dialogue_shot", "conversation":
		return ShotFunctionDialogue, nil
	case ShotFunctionEmotion, "emotional", "reaction":
		return ShotFunctionEmotion, nil
	case ShotFunctionAction, "fight", "chase":
		return ShotFunctionAction, nil
	case ShotFunctionInsert, "cutaway", "detail":
		return ShotFunctionInsert, nil
	case ShotFunctionLongTake, "long", "oner", "long-shot":
		return ShotFunctionLongTake, nil
	default:
		return "", fmt.Errorf("unsupported shot_function %q; expected establishing, narrative, dialogue, emotion, action, insert or long_take", raw)
	}
}

// ShotDurationBudget is the recommended duration band for one editorial function.
func ShotDurationBudget(function string) (min, max float64) {
	switch function {
	case ShotFunctionEstablishing:
		return 2, 5
	case ShotFunctionInsert:
		return 1, 4
	case ShotFunctionAction:
		return 1, 4
	case ShotFunctionNarrative:
		return 3, 8
	case ShotFunctionDialogue:
		return 4, 10
	case ShotFunctionEmotion:
		return 6, 12
	case ShotFunctionLongTake:
		return 8, 20
	default:
		return 3, 8
	}
}
