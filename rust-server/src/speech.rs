use serde_json::Value;

use crate::library::{find_episode, get_series};

/// Comfortable Mandarin delivery speed for short-drama dialogue.
pub const CHARS_PER_SEC: f64 = 4.5;
/// Breath before each line.
pub const LINE_GAP_SEC: f64 = 0.2;

/// CJK characters count one each; a latin word reads at about 1.5 characters.
pub fn spoken_units(text: &str) -> f64 {
    let mut units = 0.0;
    let mut in_word = false;
    for ch in text.chars() {
        if ch.is_ascii_alphanumeric() {
            if !in_word {
                units += 1.5;
                in_word = true;
            }
            continue;
        }
        in_word = false;
        if ch.is_alphanumeric() {
            units += 1.0;
        }
    }
    units
}

/// Delivery speed set on the series (else the episode) under
/// `speech_chars_per_sec`.
pub fn configured_rate(episode_id: &str) -> f64 {
    let episode = find_episode(episode_id).ok().flatten();
    let stored = |value: Option<&Value>| rate_value(value?.pointer("/state/speech_chars_per_sec")?);
    let series = episode
        .as_ref()
        .and_then(|file| file.value.get("series_id").and_then(Value::as_str))
        .and_then(|id| get_series(id).ok().flatten());
    stored(series.as_ref())
        .or_else(|| stored(episode.as_ref().map(|file| &file.value)))
        .unwrap_or(CHARS_PER_SEC)
}

fn rate_value(value: &Value) -> Option<f64> {
    value
        .as_f64()
        .or_else(|| value.as_str()?.trim().parse().ok())
        .filter(|rate| (2.0..=8.0).contains(rate))
}

/// The rate a pipeline was prepared with.
pub fn pipeline_rate(pipeline: &Value) -> f64 {
    pipeline
        .get("speech_chars_per_sec")
        .and_then(rate_value)
        .unwrap_or(CHARS_PER_SEC)
}

pub fn line_seconds(text: &str, chars_per_sec: f64) -> f64 {
    spoken_units(text) / chars_per_sec.max(1.0)
}

/// Dialogue lines of one shot that carry words.
pub fn spoken_lines(shot: &Value) -> Vec<&Value> {
    shot.get("dialogue_lines")
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter(|line| {
                    line.get("text")
                        .and_then(Value::as_str)
                        .is_some_and(|text| !text.trim().is_empty())
                })
                .collect()
        })
        .unwrap_or_default()
}

pub fn is_voiceover(line: &Value) -> bool {
    line.get("kind").and_then(Value::as_str) == Some("voiceover")
}

pub fn audio_asset(line: &Value) -> Option<&str> {
    line.get("audio_asset_id")
        .and_then(Value::as_str)
        .filter(|id| !id.trim().is_empty())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn counts_cjk_characters_and_latin_words() {
        assert_eq!(spoken_units("假基站！又是假基站！"), 8.0);
        assert_eq!(spoken_units("OK, go 出发"), 5.0);
        assert!((line_seconds("一二三四五六七八九", CHARS_PER_SEC) - 2.0).abs() < 1e-9);
    }
}
