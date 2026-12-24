/** macOS-native feedback APIs (toast / confirm). */
import { confirm as shellConfirm } from '@danqing/dq-shell';
import { $tt } from '@/utils/i18n';

export { toast } from '@danqing/dq-shell';

/** The shell dialog defaults to English buttons; follow the interface language. */
export const confirm: typeof shellConfirm = (message, title, options) =>
  shellConfirm(message, title, {
    confirmButtonText: $tt('common.confirm'),
    cancelButtonText: $tt('common.cancel'),
    ...options,
  });
