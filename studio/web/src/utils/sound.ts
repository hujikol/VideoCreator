const MUTE_KEY = 'studio_bell_muted';

let sharedAudioCtx: AudioContext | null = null;
let lastPlayedAt = 0;

function getAudioContext(): AudioContext | null {
  if (typeof window === 'undefined') return null;
  const Ctor =
    window.AudioContext ||
    (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
  if (!Ctor) return null;
  if (!sharedAudioCtx) {
    sharedAudioCtx = new Ctor();
  }
  return sharedAudioCtx;
}

export function unlockBellAudio(): void {
  const ctx = getAudioContext();
  if (ctx && ctx.state === 'suspended') {
    void ctx.resume().catch(() => {});
  }
}

export function isBellMuted(): boolean {
  try {
    return window.localStorage.getItem(MUTE_KEY) === '1';
  } catch {
    return false;
  }
}

export function setBellMuted(muted: boolean): void {
  try {
    window.localStorage.setItem(MUTE_KEY, muted ? '1' : '0');
  } catch {
    // ignore storage errors
  }
}

/**
 * Plays a pleasant two-tone bell chime using Web Audio API (zero external audio assets).
 */
export function playBellChime(force = false): void {
  if (!force && isBellMuted()) return;
  const nowMs = Date.now();
  if (!force && nowMs - lastPlayedAt < 1500) return;

  const ctx = getAudioContext();
  if (!ctx) return;

  const trigger = () => {
    lastPlayedAt = Date.now();
    const t0 = ctx.currentTime;

    const ringNote = (freq: number, startOffset: number, gainPeak: number, decaySec: number) => {
      const osc = ctx.createOscillator();
      const overtone = ctx.createOscillator();
      const gain = ctx.createGain();
      const overtoneGain = ctx.createGain();

      osc.type = 'sine';
      osc.frequency.setValueAtTime(freq, t0 + startOffset);

      overtone.type = 'triangle';
      overtone.frequency.setValueAtTime(freq * 2, t0 + startOffset);

      gain.gain.setValueAtTime(0.0001, t0 + startOffset);
      gain.gain.exponentialRampToValueAtTime(gainPeak, t0 + startOffset + 0.015);
      gain.gain.exponentialRampToValueAtTime(0.0001, t0 + startOffset + decaySec);

      overtoneGain.gain.setValueAtTime(0.0001, t0 + startOffset);
      overtoneGain.gain.exponentialRampToValueAtTime(gainPeak * 0.25, t0 + startOffset + 0.01);
      overtoneGain.gain.exponentialRampToValueAtTime(0.0001, t0 + startOffset + decaySec * 0.65);

      osc.connect(gain);
      overtone.connect(overtoneGain);
      overtoneGain.connect(gain);
      gain.connect(ctx.destination);

      osc.start(t0 + startOffset);
      overtone.start(t0 + startOffset);
      osc.stop(t0 + startOffset + decaySec + 0.05);
      overtone.stop(t0 + startOffset + decaySec + 0.05);
    };

    // Warm A5 -> E6 bell chime
    ringNote(880, 0, 0.16, 0.9);
    ringNote(1318.51, 0.14, 0.14, 1.15);
  };

  if (ctx.state === 'suspended') {
    void ctx
      .resume()
      .then(trigger)
      .catch(() => {});
  } else {
    trigger();
  }
}
