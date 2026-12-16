// Human-readable Russian labels for API values and journal messages.
// The backend keeps its event log in neutral English; the console translates
// the common operations once so every page renders the same wording.

export const STATUS_RU = {
  online: 'онлайн',
  offline: 'офлайн',
  provisioning: 'установка',
  restarting: 'рестарт',
  done: 'готово',
  found: 'найдено',
  missing: 'нет в источнике',
  downloading: 'качается',
  error: 'ошибка',
  running: 'выполняется',
  queued: 'в очереди',
  paused: 'пауза',
  stopped: 'остановлено',
  failed: 'сбой',
  pending: 'ожидает',
};

const EVENT_MESSAGES = {
  'job is created successfully': 'задача создана',
  'job is started successfully': 'задача запущена',
  'job is paused successfully': 'задача поставлена на паузу',
  'job is resumed successfully': 'задача продолжена',
  'job is stopped successfully': 'задача остановлена',
  'job is deleted successfully': 'задача удалена',
  'range leased to worker': 'диапазон выдан агенту',
  'range completed': 'диапазон завершён',
  'range released': 'диапазон освобождён',
  'worker registered': 'агент зарегистрирован',
  'worker is online': 'агент подключился',
  'worker status changed': 'статус агента изменён',
};

const EVENT_PREFIXES = [
  [/^job is created successfully$/i, 'задача создана'],
  [/^job is started successfully$/i, 'задача запущена'],
  [/^job is paused successfully$/i, 'задача поставлена на паузу'],
  [/^job is resumed successfully$/i, 'задача продолжена'],
  [/^job is stopped successfully$/i, 'задача остановлена'],
  [/^job is deleted successfully$/i, 'задача удалена'],
  [/^range leased to worker$/i, 'диапазон выдан агенту'],
  [/^range completed$/i, 'диапазон завершён'],
  [/^video (\d+) uploaded, (\d+) bytes$/i, (_, id, size) => 'видео ' + id + ' загружено · ' + fmtBytesShort(+size)],
  [/^downloading video (\d+)$/i, (_, id) => 'скачивание видео ' + id],
  [/^video (\d+) failed: (.+)$/i, (_, id, reason) => 'видео ' + id + ' не скачалось: ' + reason],
];

function fmtBytesShort(bytes) {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 КБ';
  if (bytes >= 1e9) return (bytes / 1e9).toFixed(1) + ' ГБ';
  if (bytes >= 1e6) return (bytes / 1e6).toFixed(1) + ' МБ';
  return Math.round(bytes / 1e3) + ' КБ';
}

export function eventText(event) {
  const raw = String((event && event.message) || '').trim();
  if (!raw) return 'событие';
  if (EVENT_MESSAGES[raw]) return EVENT_MESSAGES[raw];
  for (const [pattern, replacement] of EVENT_PREFIXES) {
    if (pattern.test(raw)) return raw.replace(pattern, replacement);
  }
  return raw;
}

export function plural(value, forms) {
  const n = Math.abs(Math.round(Number(value) || 0));
  const mod10 = n % 10;
  const mod100 = n % 100;
  const form = mod10 === 1 && mod100 !== 11 ? forms[0]
    : mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14) ? forms[1]
      : forms[2];
  return form;
}

export function fmtFiles(value) {
  return value + ' ' + plural(value, ['файл', 'файла', 'файлов']);
}
