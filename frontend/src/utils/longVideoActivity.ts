import { serverDate } from './serverDate';

export function activityStatusLabelKey(status: string): string {
  const map: Record<string, string> = {
    queued: 'video.longVideoActivityStatusQueued',
    running: 'video.longVideoActivityStatusRunning',
    completed: 'video.longVideoActivityStatusCompleted',
    failed: 'video.longVideoActivityStatusFailed',
    cancelled: 'video.longVideoActivityStatusCancelled',
  };
  return map[status] ?? 'video.longVideoActivityStatusUnknown';
}

export function shortActivityId(id: string, head = 8, tail = 4): string {
  const s = String(id || '').trim();
  if (s.length <= head + tail + 1) return s;
  return `${s.slice(0, head)}…${s.slice(-tail)}`;
}

export function formatActivityTime(iso: string, locale: string): string {
  if (!iso) return '';
  try {
    return new Intl.DateTimeFormat(locale.startsWith('zh') ? 'zh-CN' : 'en-US', {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    }).format(serverDate(iso));
  } catch {
    return iso;
  }
}
