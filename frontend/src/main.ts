import { createApp } from 'vue';
import { createPinia } from 'pinia';
import { registerDqIcons } from '@danqing/dq-shell';
import router from './router';
import i18n, { $tt, $mn, $md, $mvn, $pn, sendShortcutHintText } from './utils/i18n';
import { toast } from './utils/feedback';
import App from './App.vue';
import { installDanQingUi } from './plugins/dq-ui';
import { installTauriMacosShell } from './utils/desktop';
import { applyTheme } from './stores/theme';
import '@danqing/dq-tokens/dq-minimal-light.css';
import '@danqing/dq-tokens/dq-recipe-light.css';
import '@danqing/dq-ui/style.css';
import '@danqing/dq-shell/style.css';
import './styles/film-workspace.css';
import './styles/film-shell.css';
import './styles/film-buttons.css';
import '@danqing/dq-tokens/dq-tauri-macos.css';

document.documentElement.classList.add('dq-minimal-light');
installTauriMacosShell();

const app = createApp(App);
// Linked dq-ui declarations carry their own Vue type identity in the monorepo.
// Runtime Vue is deduped by Vite; bridge only the registration boundary.
registerDqIcons(app as unknown as Parameters<typeof registerDqIcons>[0]);
app.config.globalProperties.$tt = $tt;
app.config.globalProperties.$mn = $mn;
app.config.globalProperties.$md = $md;
app.config.globalProperties.$mvn = $mvn;
app.config.globalProperties.$pn = $pn;
app.config.globalProperties.$sendShortcutHint = sendShortcutHintText;

app.use(createPinia());
app.use(router);
installDanQingUi(app);
app.use(i18n);

applyTheme();
app.mount('#app');

function notifyGlobalError(title: string, message: string) {
  toast.notify({ title, message, type: 'error', duration: 6000 });
}

app.config.errorHandler = (err) => {
  console.error('Vue error:', err);
  notifyGlobalError($tt('studio.globalErrorTitle'), String((err as Error)?.message || err).substring(0, 200));
};
