package scriptparse

import (
	"fmt"
	"strings"
)

// DirectorProfile is a FUNCTIONAL directing preset: camera grammar, pacing and
// cut discipline. These are deliberately not named after real directors — a
// name is both a weak instruction to the model and a content-filter risk, while
// "hold the reaction for 2s before the reveal" is executable direction.
type DirectorProfile struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Prompt is the direction-layer guidance injected into the shot-list pass.
	Prompt string `json:"prompt"`
}

var directorProfiles = []DirectorProfile{
	{ID: "default", Label: "短剧标准", Prompt: "标准短剧调度：每场先给空间与人物关系，再按节拍切近景与反应；动作戏拆开主动作与结果；台词镜保持正反打轴线一致，反应镜落在信息落点上。"},
	{ID: "hook_fast", Label: "强钩子快节奏", Prompt: "开场 3 秒内必须出现异常画面或冲突台词，不用空镜慢热。优先短镜与快切，单镜 2-5s 为主；每 15 秒安排一次信息增量或情绪反转；省略过渡性走位，直接进入冲突现场。结尾镜头停在钩子动作或表情上，不收成平稳全景。"},
	{ID: "emotional_close", Label: "情绪细腻", Prompt: "以人物表演为中心：多用近景与特写承载微表情，反应镜可以长于台词镜；关键情绪转折前留 1-2 秒呼吸与停顿，不用配乐式煽情动作。运镜以固定机位和极缓推近为主，避免炫技打断表演。同一情绪不在相邻镜头里重复表达。"},
	{ID: "action_clean", Label: "动作清晰", Prompt: "动作戏以因果与方向为先：每个招式拆成起手、接触、落点，受击与反击分镜；严守轴线与出入画方向，屏幕左右不在切镜间跳变。插入镜只用于关键道具与伤势。快切靠短镜，不靠单镜内塞多个动作。"},
	{ID: "noir_tension", Label: "悬疑压迫", Prompt: "悬疑与压迫感来自信息控制：先给局部与阴影，再给全貌；用前景遮挡、门框与镜面制造层级；关键揭示前插入一个不相干的安静细节作停顿。光线保持有动机的低照度，人物可以背对镜头。避免用急推和抖动代替悬念。"},
	{ID: "slice_of_life", Label: "生活流", Prompt: "生活化调度：中全景为主，保留环境动作与真实的零碎动作；台词之间允许沉默、做事与走位，不把每句台词都切成正面特写。镜头长度跟随动作完成度，允许结尾留白与未完成的姿态。"},
}

// DirectorProfiles lists the selectable directing presets.
func DirectorProfiles() []DirectorProfile {
	out := make([]DirectorProfile, len(directorProfiles))
	copy(out, directorProfiles)
	return out
}

// DirectorProfileByID resolves a profile id; empty means the default preset.
func DirectorProfileByID(id string) (DirectorProfile, bool) {
	key := strings.TrimSpace(id)
	if key == "" {
		key = "default"
	}
	for _, profile := range directorProfiles {
		if profile.ID == key {
			return profile, true
		}
	}
	return DirectorProfile{}, false
}

// NormalizeDirectorProfile validates an LLM- or user-supplied profile id.
func NormalizeDirectorProfile(id string) (DirectorProfile, error) {
	profile, ok := DirectorProfileByID(id)
	if !ok {
		return DirectorProfile{}, fmt.Errorf("unknown director_profile_id %q; choose one from the fixed list", id)
	}
	return profile, nil
}

func directorProfilePrompt() string {
	rows := make([]string, 0, len(directorProfiles))
	for _, profile := range directorProfiles {
		rows = append(rows, fmt.Sprintf("- %s: %s", profile.ID, profile.Label))
	}
	return "## Directing profiles\nChoose exactly one director_profile_id from this fixed list, matching the episode's genre and pacing needs. Never invent an id.\n" + strings.Join(rows, "\n")
}

// directorProfileGuidance injects the active preset into both direction passes.
func directorProfileGuidance(pipe *ScriptPipeline) string {
	id := ""
	if pipe != nil && pipe.StoryMap != nil {
		id = pipe.StoryMap.DirectorProfileID
	}
	profile, ok := DirectorProfileByID(id)
	if !ok {
		return ""
	}
	return "\n\n## Directing profile: " + profile.ID + "（" + profile.Label + "）\n" + profile.Prompt +
		"\nThis profile guides camera, pacing and cut choices only. It never overrides locked story facts, beat coverage, durations budgets, axis continuity or the seam rules."
}

// applyDirectorProfileOverride applies an explicit per-run user choice.
func applyDirectorProfileOverride(pipe *ScriptPipeline, opts ProcessOpts) error {
	id := strings.TrimSpace(opts.DirectorProfileID)
	if id == "" || pipe == nil || pipe.StoryMap == nil {
		return nil
	}
	profile, err := NormalizeDirectorProfile(id)
	if err != nil {
		return err
	}
	pipe.StoryMap.DirectorProfileID = profile.ID
	return nil
}
