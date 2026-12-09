/**
 * One-shot GPS lookup for interactive glasses AI requests.
 * Prefers the official Even Hub SDK native bridge (bridge.getAppLocation) so
 * no WebView browser permission dialog appears. Falls back to browser
 * navigator.geolocation only when running outside the Even Hub bridge.
 */
function formatLocation(coords) {
  if (!coords) return null;
  const lat = Number(coords.latitude);
  const lon = Number(coords.longitude);
  if (!Number.isFinite(lat) || !Number.isFinite(lon)) return null;
  const payload = { lat, lon };
  if (coords.accuracy !== undefined && coords.accuracy !== null && Number.isFinite(Number(coords.accuracy))) {
    payload.acc = Number(coords.accuracy);
  }
  return JSON.stringify(payload);
}

export function requestOneShotLocation({
  bridge = null,
  geolocation = typeof navigator !== 'undefined' ? navigator.geolocation : null,
  signal = null,
  timeoutMs = 2500,
  maximumAgeMs = 60000,
} = {}) {
  if (signal?.aborted) {
    return Promise.resolve(null);
  }
  const boundedTimeout = Math.max(200, Number(timeoutMs) || 2500);

  // 1. Official Even Hub SDK native location bridge (no WebView dialog).
  if (bridge && typeof bridge.getAppLocation === 'function') {
    return new Promise((resolve) => {
      let settled = false;
      const finish = (value) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        if (signal) signal.removeEventListener('abort', onAbort);
        resolve(value);
      };
      const onAbort = () => finish(null);
      if (signal) signal.addEventListener('abort', onAbort, { once: true });
      const timer = setTimeout(() => finish(null), boundedTimeout);

      Promise.resolve()
        .then(() => bridge.getAppLocation({ accuracy: 'medium', timeoutMs: boundedTimeout }))
        .then((loc) => finish(formatLocation(loc)))
        .catch(() => finish(null));
    });
  }

  // 2. Fallback for non-Even-Hub browser environments (e.g. local dev).
  if (!geolocation || typeof geolocation.getCurrentPosition !== 'function') {
    return Promise.resolve(null);
  }
  return new Promise((resolve) => {
    let settled = false;
    const finish = (value) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      if (signal) signal.removeEventListener('abort', onAbort);
      resolve(value);
    };
    const onAbort = () => finish(null);
    if (signal) signal.addEventListener('abort', onAbort, { once: true });
    const timer = setTimeout(() => finish(null), boundedTimeout);

    try {
      geolocation.getCurrentPosition(
        (position) => finish(formatLocation(position?.coords)),
        () => finish(null),
        {
          enableHighAccuracy: false,
          timeout: boundedTimeout,
          maximumAge: Math.max(0, Number(maximumAgeMs) || 0),
        },
      );
    } catch {
      finish(null);
    }
  });
}
