import { applyDqTheme } from '@danqing/dq-tokens';
import { syncTauriWindowTheme } from '@/utils/desktop';

export function applyTheme(): void {
  applyDqTheme('minimal-light');
  document.documentElement.classList.add('film-studio');
  syncTauriWindowTheme(false);
}
