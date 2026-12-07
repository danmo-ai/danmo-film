package scriptparse

import (
	"fmt"
	"strings"
)

// VisualStyle is a fixed production style preset. The id is stable; prompt is
// the visual treatment injected into image prompts.
type VisualStyle struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Prompt string `json:"prompt"`
}

var visualStyles = []VisualStyle{
	{ID: "realistic_cinema", Label: "写实电影", Prompt: "写实电影质感，真实光影，自然肤色，电影级景深与构图"},
	{ID: "realistic_drama", Label: "写实刑侦", Prompt: "写实刑侦剧质感，冷色调，低饱和，纪实手持摄影，真实环境光"},
	{ID: "ink_wash", Label: "水墨", Prompt: "水墨动画，宣纸质感，墨色晕染，留白构图，淡彩点缀"},
	{ID: "crayon", Label: "蜡笔", Prompt: "蜡笔手绘，粗糙纸纹，稚拙线条，暖色蜡笔质感，儿童画氛围"},
	{ID: "chinese_comic", Label: "国漫", Prompt: "国漫二维动画，清晰线稿，平涂上色，东方场景与服饰细节"},
	{ID: "anime", Label: "日系动画", Prompt: "日系动画，赛璐璐上色，干净线条，柔和光影，通透色彩"},
	{ID: "manga_bw", Label: "黑白漫画", Prompt: "黑白漫画，网点纸质感，强对比线稿，分镜式构图"},
	{ID: "guofeng_3d", Label: "3D 国风", Prompt: "3D 国风动画，PBR 材质，东方服饰细节，电影级灯光与景深"},
	{ID: "animation_3d", Label: "3D 动画", Prompt: "3D 动画电影，圆润造型，柔和全局光，卡通比例，细腻材质"},
	{ID: "claymation", Label: "粘土定格", Prompt: "粘土定格动画，手工质感，微缩布景，柔和棚拍光，指纹与接缝细节"},
	{ID: "pixel_art", Label: "像素", Prompt: "像素艺术，16-bit 游戏画面，硬边像素，有限色板，复古氛围"},
	{ID: "cyberpunk", Label: "赛博朋克", Prompt: "赛博朋克，霓虹灯光，湿润街道反光，高对比青紫冷调"},
	{ID: "noir", Label: "黑色电影", Prompt: "黑色电影，硬光阴影，低饱和，烟雾与百叶窗光斑，强反差"},
	{ID: "film_grain", Label: "胶片电影", Prompt: "胶片电影，细腻颗粒，暖色高光，轻微漏光，宽银幕构图"},
	{ID: "korean_drama", Label: "韩剧质感", Prompt: "韩剧质感，柔光，干净肤色，浅景深，精致生活化场景"},
	{ID: "japanese_live", Label: "日剧质感", Prompt: "日剧质感，自然光，低饱和，生活化构图，克制表演氛围"},
	{ID: "ancient_chinese", Label: "古风唯美", Prompt: "古风唯美，纱幔与庭院，柔和逆光，淡雅色调，东方留白"},
	{ID: "wuxia", Label: "武侠江湖", Prompt: "武侠江湖，冷青山林，雾气，动态衣袂，硬朗轮廓与剑气感"},
	{ID: "scifi", Label: "科幻", Prompt: "科幻硬表面，金属材质，冷白灯光，体积雾，精密机械细节"},
	{ID: "horror", Label: "恐怖", Prompt: "恐怖电影，低照度，冷绿阴影，强反差，压迫式构图"},
	{ID: "warm_family", Label: "温暖家庭", Prompt: "温暖家庭剧，柔光，暖色调，生活质感，自然肤色"},
	{ID: "documentary", Label: "纪录片", Prompt: "纪录片质感，自然光，手持摄影，真实环境，低干预构图"},
	{ID: "retro_hk", Label: "港风复古", Prompt: "港风复古，霓虹招牌，胶片颗粒，暖绿调，怀旧都市夜景"},
	{ID: "minimalist", Label: "极简", Prompt: "极简构图，大面积留白，低饱和，干净光线，克制视觉元素"},
}

func VisualStyles() []VisualStyle {
	out := make([]VisualStyle, len(visualStyles))
	copy(out, visualStyles)
	return out
}

func VisualStyleByID(id string) (VisualStyle, bool) {
	key := strings.TrimSpace(id)
	for _, style := range visualStyles {
		if style.ID == key {
			return style, true
		}
	}
	return VisualStyle{}, false
}

func visualStylePrompt() string {
	rows := make([]string, 0, len(visualStyles))
	for _, style := range visualStyles {
		rows = append(rows, fmt.Sprintf("- %s: %s (%s)", style.ID, style.Label, style.Prompt))
	}
	return "## Visual styles\nChoose exactly one visual_style_id from this fixed list for the episode. " +
		"Use the script's genre, mood and style cues. Never invent an id.\n" + strings.Join(rows, "\n")
}

func inferVisualStyle(text string) (VisualStyle, bool) {
	value := strings.ToLower(strings.TrimSpace(text))
	matches := []struct {
		keywords []string
		id       string
	}{
		{[]string{"水墨", "墨色", "宣纸", "写意"}, "ink_wash"},
		{[]string{"蜡笔", "儿童画"}, "crayon"},
		{[]string{"像素", "16-bit", "16bit"}, "pixel_art"},
		{[]string{"粘土", "定格"}, "claymation"},
		{[]string{"赛博", "霓虹", "cyber"}, "cyberpunk"},
		{[]string{"黑白", "漫画", "manga"}, "manga_bw"},
		{[]string{"国漫", "二维动画"}, "chinese_comic"},
		{[]string{"日系", "赛璐璐", "anime"}, "anime"},
		{[]string{"3d", "三维"}, "animation_3d"},
		{[]string{"古风", "唯美", "古装"}, "ancient_chinese"},
		{[]string{"武侠", "江湖"}, "wuxia"},
		{[]string{"科幻", "机械", "未来"}, "scifi"},
		{[]string{"恐怖", "惊悚"}, "horror"},
		{[]string{"港风", "复古"}, "retro_hk"},
		{[]string{"极简", "留白"}, "minimalist"},
		{[]string{"黑色电影", "noir", "硬光"}, "noir"},
		{[]string{"纪录片", "纪实"}, "documentary"},
		{[]string{"刑侦", "悬疑", "犯罪"}, "realistic_drama"},
		{[]string{"写实", "电影"}, "realistic_cinema"},
	}
	for _, row := range matches {
		for _, keyword := range row.keywords {
			if strings.Contains(value, keyword) {
				if style, ok := VisualStyleByID(row.id); ok {
					return style, true
				}
			}
		}
	}
	return VisualStyle{}, false
}

// NormalizeVisualStyle validates the LLM choice, or infers one from the style
// prose. An unknown style without visual cues stays unselected.
func NormalizeVisualStyle(id, styleAnchor string) (VisualStyle, bool) {
	if style, ok := VisualStyleByID(id); ok {
		return style, true
	}
	return inferVisualStyle(styleAnchor)
}
