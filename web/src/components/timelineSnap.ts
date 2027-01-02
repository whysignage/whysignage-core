const MIN_MS = 500;
const MAX_MS = 3_600_000;
const SECOND_MS = 1000;
const MAGNET_SCREEN_PX = 6;
const MAX_MAGNET_MS = 400;

function clampMs(ms: number): number {
  const rounded = Math.round(ms);
  if (rounded < MIN_MS) {
    return MIN_MS;
  }
  if (rounded > MAX_MS) {
    return MAX_MS;
  }
  return rounded;
}

export function snapResize(
  rawMs: number,
  msPerPixel: number,
  enabled: boolean,
  fitMs: number | null,
): { ms: number; target: boolean } {
  if (!Number.isFinite(rawMs)) {
    return { ms: MIN_MS, target: false };
  }

  if (!enabled) {
    return { ms: clampMs(rawMs), target: false };
  }

  if (fitMs !== null && Number.isFinite(fitMs) && fitMs >= MIN_MS && fitMs <= MAX_MS) {
    const targetMs = Math.round(fitMs);
    const magnetThresholdMs =
      Number.isFinite(msPerPixel) && msPerPixel > 0
        ? Math.min(msPerPixel * MAGNET_SCREEN_PX, MAX_MAGNET_MS)
        : 0;

    if (Math.abs(rawMs - targetMs) <= magnetThresholdMs) {
      return { ms: targetMs, target: true };
    }
  }

  const nearestSecondMs = Math.round(rawMs / SECOND_MS) * SECOND_MS;
  return { ms: clampMs(nearestSecondMs), target: false };
}
