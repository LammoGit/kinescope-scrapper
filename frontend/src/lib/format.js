// Pure DOM and formatting helpers shared by the console pages.
// Keeping them here makes the main application file focused on state and
// rendering instead of utility one-liners.

export const $ = (selector) => document.querySelector(selector);
export const $$ = (selector) => [...document.querySelectorAll(selector)];

export const setHTML = (el, html) => {
  if (el && el.innerHTML !== html) el.innerHTML = html;
};

export const esc = (value) =>
  String(value).replace(/[&<>"']/g, (char) => ({
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;',
  }[char]));

export const clamp = (value, min, max) => Math.max(min, Math.min(max, value));

export const fmtN = (value) => new Intl.NumberFormat('ru-RU').format(Math.round(value));

export const fmtB = (bytes) =>
  bytes >= 1e12 ? (bytes / 1e12).toFixed(2) + ' ТБ'
    : bytes >= 1e9 ? (bytes / 1e9).toFixed(2) + ' ГБ'
    : bytes >= 1e6 ? (bytes / 1e6).toFixed(1) + ' МБ'
    : Math.round(bytes / 1e3) + ' КБ';

export const fmtDur = (seconds) => {
  seconds = Math.max(0, Math.round(seconds));
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = seconds % 60;
  return h
    ? h + ':' + String(m).padStart(2, '0') + ':' + String(s).padStart(2, '0')
    : m + ':' + String(s).padStart(2, '0');
};

export const fmtDate = (value) =>
  new Date(value).toLocaleDateString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric' });

export const fmtTime = (value) =>
  new Date(value).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit', second: '2-digit' });

export const fmtEta = (seconds) => {
  if (!isFinite(seconds) || seconds <= 0) return '—';
  if (seconds > 3600) return Math.floor(seconds / 3600) + ' ч ' + Math.round((seconds % 3600) / 60) + ' м';
  if (seconds > 60) return Math.round(seconds / 60) + ' мин';
  return Math.round(seconds) + ' с';
};

export const ts = (value) => {
  if (!value) return null;
  const time = new Date(value).getTime();
  return time > 0 ? time : null;
};

export const HEARTBEAT_TTL_MS = 30000;

export const fmtUptime = (seconds) => {
  seconds = Math.max(0, Math.floor(seconds));
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  const rest = seconds % 60;
  const clock =
    String(hours).padStart(2, '0') + ':' +
    String(minutes).padStart(2, '0') + ':' +
    String(rest).padStart(2, '0');
  return days ? days + 'д ' + clock : clock;
};

// Deterministic pseudo-random generator used by the chart demo series.
export const mulberry = (seed) => () => {
  seed |= 0;
  seed = (seed + 0x6D2B79F5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};

export const niceMax = (value) => {
  if (value <= 0) return 1;
  const power = Math.pow(10, Math.floor(Math.log10(value)));
  const normalized = value / power;
  return (normalized <= 1 ? 1 : normalized <= 2 ? 2 : normalized <= 5 ? 5 : 10) * power;
};
