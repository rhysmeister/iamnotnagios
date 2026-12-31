/* IANN theme switching. Loaded in <head> so the saved theme applies before
 * the page paints. Themes are CSS blocks [data-theme="ID"] in themes.css
 * (built-in) and theme.css (server.theme_css); /api/themes lists them.
 *
 * The user's choice is kept in localStorage ('iann.theme'). With no choice the
 * server default (server.theme) applies. 'system' follows the OS preference
 * using the built-in 'light' and 'dark' themes.
 */
'use strict';

(function () {
  const KEY = 'iann.theme';
  const root = document.documentElement;
  const mq = window.matchMedia ? window.matchMedia('(prefers-color-scheme: light)') : { matches: false, addEventListener() {} };
  let serverDefault = 'system';
  let themes = [];
  const listeners = [];

  const stored = () => { try { return localStorage.getItem(KEY); } catch (e) { return null; } };
  const choice = () => stored() || serverDefault;
  const known = (id) => !themes.length || themes.some((t) => t.id === id);
  function resolve(id) {
    if (!id || id === 'system' || !known(id)) return mq.matches ? 'light' : 'dark';
    return id;
  }
  function apply() {
    const id = resolve(choice());
    const changed = root.dataset.theme !== id;
    root.dataset.theme = id;
    const t = themes.find((x) => x.id === id);
    root.style.colorScheme = t ? t.scheme : '';
    if (changed) listeners.forEach((fn) => fn(id));
  }

  /** Read a theme's colours by rendering a hidden probe element with it. */
  function swatch(id) {
    const p = document.createElement('div');
    p.dataset.theme = resolve(id);
    p.style.cssText = 'position:absolute;width:0;height:0;overflow:hidden;visibility:hidden';
    document.body.appendChild(p);
    const cs = getComputedStyle(p);
    const v = (n) => cs.getPropertyValue(n).trim();
    const out = { bg: v('--bg'), panel: v('--panel-solid'), text: v('--text'), text2: v('--text2'), border: v('--border2'),
      accent: v('--accent'), accent2: v('--accent2'), ok: v('--ok'), warn: v('--warn'), crit: v('--crit'), font: v('--font') };
    p.remove();
    return out;
  }

  window.IANN_THEME = {
    /** themes from /api/themes: [{id, label, scheme, custom}] */
    list: () => themes.slice(),
    /** what the user picked ('system', a theme id) – or the server default */
    choice,
    /** true when the user has not picked and follows the server default */
    isDefault: () => !stored(),
    serverDefault: () => serverDefault,
    /** the theme id in effect */
    current: () => root.dataset.theme,
    label(id) {
      if (id === 'system') return 'System';
      const t = themes.find((x) => x.id === id);
      return t ? t.label : id;
    },
    /** set(null) clears the user's choice and returns to the server default */
    set(id) {
      try { if (id) localStorage.setItem(KEY, id); else localStorage.removeItem(KEY); } catch (e) { /* private mode */ }
      apply();
      listeners.forEach((fn) => fn(root.dataset.theme));
    },
    onChange: (fn) => listeners.push(fn),
    swatch,
    async load() {
      try {
        const r = await fetch('/api/themes', { credentials: 'same-origin' });
        if (r.ok) {
          const d = await r.json();
          themes = d.themes || [];
          serverDefault = d.default || 'system';
        }
      } catch (e) { /* keep defaults */ }
      apply();
    },
  };

  mq.addEventListener('change', () => { if (resolve(choice()) !== root.dataset.theme || choice() === 'system') apply(); });
  // Apply the saved choice at once (the theme list isn't known yet), then check it against the server.
  apply();
  window.IANN_THEME.load();
}());
