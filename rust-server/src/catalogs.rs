use serde_json::{json, Value};

pub fn visual_styles() -> Value {
    json!([
        {"id":"realistic_cinema","label":"写实电影","prompt":"写实电影质感，真实光影，自然肤色，电影级景深与构图"},
        {"id":"realistic_drama","label":"写实刑侦","prompt":"写实刑侦剧质感，冷色调，低饱和，纪实手持摄影，真实环境光"},
        {"id":"ink_wash","label":"水墨","prompt":"水墨动画，宣纸质感，墨色晕染，留白构图，淡彩点缀"},
        {"id":"crayon","label":"蜡笔","prompt":"蜡笔手绘，粗糙纸纹，稚拙线条，暖色蜡笔质感，儿童画氛围"},
        {"id":"chinese_comic","label":"国漫","prompt":"国漫二维动画，清晰线稿，平涂上色，东方场景与服饰细节"},
        {"id":"anime","label":"日系动画","prompt":"日系动画，赛璐璐上色，干净线条，柔和光影，通透色彩"},
        {"id":"manga_bw","label":"黑白漫画","prompt":"黑白漫画，网点纸质感，强对比线稿，分镜式构图"},
        {"id":"guofeng_3d","label":"3D 国风","prompt":"3D 国风动画，PBR 材质，东方服饰细节，电影级灯光与景深"},
        {"id":"animation_3d","label":"3D 动画","prompt":"3D 动画电影，圆润造型，柔和全局光，卡通比例，细腻材质"},
        {"id":"claymation","label":"粘土定格","prompt":"粘土定格动画，手工质感，微缩布景，柔和棚拍光，指纹与接缝细节"},
        {"id":"pixel_art","label":"像素","prompt":"像素艺术，16-bit 游戏画面，硬边像素，有限色板，复古氛围"},
        {"id":"cyberpunk","label":"赛博朋克","prompt":"赛博朋克，霓虹灯光，湿润街道反光，高对比青紫冷调"},
        {"id":"noir","label":"黑色电影","prompt":"黑色电影，硬光阴影，低饱和，烟雾与百叶窗光斑，强反差"},
        {"id":"film_grain","label":"胶片电影","prompt":"胶片电影，细腻颗粒，暖色高光，轻微漏光，宽银幕构图"},
        {"id":"korean_drama","label":"韩剧质感","prompt":"韩剧质感，柔光，干净肤色，浅景深，精致生活化场景"},
        {"id":"japanese_live","label":"日剧质感","prompt":"日剧质感，自然光，低饱和，生活化构图，克制表演氛围"},
        {"id":"ancient_chinese","label":"古风唯美","prompt":"古风唯美，纱幔与庭院，柔和逆光，淡雅色调，东方留白"},
        {"id":"wuxia","label":"武侠江湖","prompt":"武侠江湖，冷青山林，雾气，动态衣袂，硬朗轮廓与剑气感"},
        {"id":"scifi","label":"科幻","prompt":"科幻硬表面，金属材质，冷白灯光，体积雾，精密机械细节"},
        {"id":"horror","label":"恐怖","prompt":"恐怖电影，低照度，冷绿阴影，强反差，压迫式构图"},
        {"id":"warm_family","label":"温暖家庭","prompt":"温暖家庭剧，柔光，暖色调，生活质感，自然肤色"},
        {"id":"documentary","label":"纪录片","prompt":"纪录片质感，自然光，手持摄影，真实环境，低干预构图"},
        {"id":"retro_hk","label":"港风复古","prompt":"港风复古，霓虹招牌，胶片颗粒，暖绿调，怀旧都市夜景"},
        {"id":"minimalist","label":"极简","prompt":"极简构图，大面积留白，低饱和，干净光线，克制视觉元素"}
    ])
}

pub fn voice_presets() -> Value {
    json!([
        {"id":"deep_calm_male","description":"低沉、克制、语速偏慢的成年男声","gender":"male","age":"adult","tags":["calm","lead"]},
        {"id":"bright_young_male","description":"明亮、干净、略带少年感的青年男声","gender":"male","age":"young","tags":["bright"]},
        {"id":"hoarse_mid_male","description":"沙哑、粗粝、带疲惫感的中年男声","gender":"male","age":"mid","tags":["rough"]},
        {"id":"warm_uncle_male","description":"温厚、沉稳、略带笑意的中年男声","gender":"male","age":"mid","tags":["warm"]},
        {"id":"cold_sharp_male","description":"冷峻、锋利、吐字利落的青年男声","gender":"male","age":"young","tags":["cold"]},
        {"id":"nervous_young_male","description":"紧张、急促、气息不稳的青年男声","gender":"male","age":"young","tags":["nervous"]},
        {"id":"sinister_low_male","description":"阴冷、低沉、尾音拖长的男声","gender":"male","age":"adult","tags":["sinister"]},
        {"id":"elderly_raspy_male","description":"苍老、沙哑、气声明显的老年男声","gender":"male","age":"old","tags":["elderly"]},
        {"id":"rough_shouty_male","description":"粗犷、音量偏大、带江湖气的男声","gender":"male","age":"adult","tags":["rough"]},
        {"id":"soft_gentle_female","description":"柔和、温和、语速平缓的成年女声","gender":"female","age":"adult","tags":["soft"]},
        {"id":"clear_direct_female","description":"清脆、直接、节奏偏快的青年女声","gender":"female","age":"young","tags":["clear"]},
        {"id":"mature_elegant_female","description":"成熟、优雅、偏低沉的成年女声","gender":"female","age":"adult","tags":["elegant"]},
        {"id":"sweet_young_female","description":"甜美、轻快、带少女感的年轻女声","gender":"female","age":"young","tags":["sweet"]},
        {"id":"sharp_assertive_female","description":"干练、果断、略带压迫感的职业女声","gender":"female","age":"adult","tags":["assertive"]},
        {"id":"elderly_warm_female","description":"苍老、温和、语速缓慢的老年女声","gender":"female","age":"old","tags":["elderly"]},
        {"id":"whisper_tense_female","description":"压低音量、紧张、气息感强的女声","gender":"female","age":"adult","tags":["whisper"]},
        {"id":"child_bright","description":"清脆、天真、音调偏高的儿童声","gender":"child","age":"child","tags":["child"]},
        {"id":"narrator_documentary","description":"纪录片旁白，沉稳中性、清晰克制","gender":"neutral","age":"adult","tags":["narrator"]}
    ])
}

pub fn director_profile_prompt(id: &str) -> String {
    format!(
        "{} {}",
        director_profile_intent(id),
        crate::craft_lint::director_grammar_prompt(id)
    )
}

fn director_profile_intent(id: &str) -> &'static str {
    match id {
        "hook_fast" => "Strong hook and fast pace: reveal the conflict early, compress repetition, and prefer decisive turns.",
        "emotional_close" => "Emotional close observation: protect reaction time, eyelines, restrained performance and meaningful pauses within the duration budget.",
        "action_clean" => "Clean action: preserve geography, screen direction, readable cause/effect and physically executable movement.",
        "noir_tension" => "Noir tension: use motivated occlusion, controlled information reveal and sustained pressure without obscuring required action.",
        "slice_of_life" => "Slice of life: favor natural behavior and ambient continuity while retaining the episode hook and turn contract.",
        _ => "Standard short drama: clear spatial continuity, economical coverage, legible performance and a strong causal chain.",
    }
}

pub fn director_profiles() -> Value {
    json!([
        {"id":"default","label":"短剧标准"},
        {"id":"hook_fast","label":"强钩子快节奏"},
        {"id":"emotional_close","label":"情绪细腻"},
        {"id":"action_clean","label":"动作清晰"},
        {"id":"noir_tension","label":"悬疑压迫"},
        {"id":"slice_of_life","label":"生活流"}
    ])
}
