/** Audio profiles also expose ASR/transcription models. Voice binding and
 * dialogue TTS must never pick those; keep only synthesis-capable ids. */
export function isTtsAudioModel(id: string): boolean {
  const value = String(id || '').trim().toLowerCase();
  if (!value) return false;
  if (/(^|[/_-])(asr|stt|whisper|transcri|transcription|speech[-_]?recognition|audio[-_]?understanding)([/_-]|$)/.test(value)) {
    return false;
  }
  return true;
}
