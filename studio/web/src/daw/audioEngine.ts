import type { DAWMasterFX, DAWProjectSession, DAWTrack, DAWTrackFX } from '../types';

function dbToGain(db: number): number {
  if (db <= -59) return 0;
  return Math.pow(10, db / 20);
}

interface TrackChain {
  input: GainNode;
  hp: BiquadFilterNode;
  lp: BiquadFilterNode;
  eqLow: BiquadFilterNode;
  eqMid: BiquadFilterNode;
  eqHigh: BiquadFilterNode;
  comp: DynamicsCompressorNode;
  dryGain: GainNode;
  wetGain: GainNode;
  convolver: ConvolverNode;
  volGain: GainNode;
  pan: StereoPannerNode;
}

function createRoomImpulse(ctx: AudioContext, seconds = 1.6, decay = 2.6): AudioBuffer {
  const rate = ctx.sampleRate;
  const length = Math.max(1, Math.floor(rate * seconds));
  const impulse = ctx.createBuffer(2, length, rate);
  for (let ch = 0; ch < 2; ch++) {
    const data = impulse.getChannelData(ch);
    for (let i = 0; i < length; i++) {
      const t = i / length;
      data[i] = (Math.random() * 2 - 1) * Math.pow(1 - t, decay);
    }
  }
  return impulse;
}

export class DAWAudioEngine {
  private ctx: AudioContext | null = null;
  private buffers = new Map<string, AudioBuffer>();
  private loadingPromises = new Map<string, Promise<AudioBuffer>>();
  private activeSources: AudioBufferSourceNode[] = [];
  private trackChains = new Map<string, TrackChain>();
  private masterChain: TrackChain | null = null;
  private analyserL: AnalyserNode | null = null;
  private analyserR: AnalyserNode | null = null;
  private impulseBuffer: AudioBuffer | null = null;

  private isPlaying = false;
  private playStartCtxTime = 0;
  private playStartOffsetSec = 0;
  private rafId: number | null = null;

  private ensureContext(): AudioContext {
    if (!this.ctx) {
      const AC = window.AudioContext || (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext;
      this.ctx = new AC({ sampleRate: 48000 });
      this.impulseBuffer = createRoomImpulse(this.ctx);
    }
    if (this.ctx.state === 'suspended') {
      void this.ctx.resume();
    }
    return this.ctx;
  }

  async loadAudioBuffer(url: string): Promise<AudioBuffer> {
    const existing = this.buffers.get(url);
    if (existing) return existing;

    const inflight = this.loadingPromises.get(url);
    if (inflight) return inflight;

    const p = (async () => {
      const ctx = this.ensureContext();
      const resp = await fetch(url);
      if (!resp.ok) {
        throw new Error(`Failed to fetch audio ${url} (${resp.status})`);
      }
      const arr = await resp.arrayBuffer();
      const decoded = await ctx.decodeAudioData(arr);
      this.buffers.set(url, decoded);
      return decoded;
    })();
    this.loadingPromises.set(url, p);
    try {
      return await p;
    } finally {
      this.loadingPromises.delete(url);
    }
  }

  private buildChain(ctx: AudioContext, destination: AudioNode): TrackChain {
    const input = ctx.createGain();
    const hp = ctx.createBiquadFilter();
    hp.type = 'highpass';
    hp.frequency.value = 20;

    const lp = ctx.createBiquadFilter();
    lp.type = 'lowpass';
    lp.frequency.value = 20000;

    const eqLow = ctx.createBiquadFilter();
    eqLow.type = 'lowshelf';
    eqLow.frequency.value = 120;
    eqLow.gain.value = 0;

    const eqMid = ctx.createBiquadFilter();
    eqMid.type = 'peaking';
    eqMid.frequency.value = 1000;
    eqMid.Q.value = 1.0;
    eqMid.gain.value = 0;

    const eqHigh = ctx.createBiquadFilter();
    eqHigh.type = 'highshelf';
    eqHigh.frequency.value = 6000;
    eqHigh.gain.value = 0;

    const comp = ctx.createDynamicsCompressor();
    comp.attack.value = 0.01;
    comp.release.value = 0.12;
    comp.ratio.value = 1;
    comp.threshold.value = -12;

    const dryGain = ctx.createGain();
    const wetGain = ctx.createGain();
    const convolver = ctx.createConvolver();
    if (this.impulseBuffer) {
      convolver.buffer = this.impulseBuffer;
    }
    const volGain = ctx.createGain();
    const pan = ctx.createStereoPanner();

    input.connect(hp);
    hp.connect(lp);
    lp.connect(eqLow);
    eqLow.connect(eqMid);
    eqMid.connect(eqHigh);
    eqHigh.connect(comp);

    comp.connect(dryGain);
    dryGain.connect(volGain);

    comp.connect(convolver);
    convolver.connect(wetGain);
    wetGain.connect(volGain);

    volGain.connect(pan);
    pan.connect(destination);

    return { input, hp, lp, eqLow, eqMid, eqHigh, comp, dryGain, wetGain, convolver, volGain, pan };
  }

  private applyFXToChain(chain: TrackChain, fx: DAWTrackFX, volumeDB: number, pan: number, audible: boolean) {
    const ctx = this.ctx;
    if (!ctx) return;
    const now = ctx.currentTime;
    chain.hp.frequency.setTargetAtTime(Math.max(20, Math.min(12000, fx.high_pass_hz || 20)), now, 0.015);
    chain.lp.frequency.setTargetAtTime(Math.max(100, Math.min(20000, fx.low_pass_hz || 20000)), now, 0.015);
    chain.eqLow.gain.setTargetAtTime(Math.max(-18, Math.min(18, fx.eq_low_db || 0)), now, 0.015);
    chain.eqMid.gain.setTargetAtTime(Math.max(-18, Math.min(18, fx.eq_mid_db || 0)), now, 0.015);
    chain.eqHigh.gain.setTargetAtTime(Math.max(-18, Math.min(18, fx.eq_high_db || 0)), now, 0.015);

    const ratio = Math.max(1, Math.min(20, fx.comp_ratio || 1));
    chain.comp.ratio.setTargetAtTime(ratio, now, 0.015);
    chain.comp.threshold.setTargetAtTime(Math.max(-40, Math.min(0, fx.comp_threshold_db ?? -12)), now, 0.015);

    const mix = Math.max(0, Math.min(1, fx.reverb_mix || 0));
    chain.dryGain.gain.setTargetAtTime(1 - mix * 0.5, now, 0.015);
    chain.wetGain.gain.setTargetAtTime(mix, now, 0.015);

    chain.volGain.gain.setTargetAtTime(audible ? dbToGain(volumeDB) : 0, now, 0.015);
    chain.pan.pan.setTargetAtTime(Math.max(-1, Math.min(1, pan || 0)), now, 0.015);
  }

  updateMixState(session: DAWProjectSession) {
    if (!this.ctx || !this.masterChain) return;
    const anySolo = session.tracks.some((t) => t.solo);
    for (const tr of session.tracks) {
      const ch = this.trackChains.get(tr.id);
      if (ch) {
        const audible = !tr.mute && (!anySolo || tr.solo);
        this.applyFXToChain(ch, tr.fx, tr.volume_db, tr.pan, audible);
      }
    }
    const m: DAWMasterFX = session.master_fx;
    this.applyFXToChain(this.masterChain, m, m.volume_db, 0, true);
  }

  async play(
    session: DAWProjectSession,
    fromSec: number,
    opts: {
      loop: boolean;
      loopStart: number;
      loopEnd: number;
      onTick: (sec: number, meterL: number, meterR: number) => void;
      onEnded: () => void;
    },
  ): Promise<void> {
    this.stopSourcesOnly();
    const ctx = this.ensureContext();

    // Ensure master bus & analysers exist
    if (!this.masterChain) {
      const splitter = ctx.createChannelSplitter(2);
      this.analyserL = ctx.createAnalyser();
      this.analyserR = ctx.createAnalyser();
      this.analyserL.fftSize = 256;
      this.analyserR.fftSize = 256;

      this.masterChain = this.buildChain(ctx, ctx.destination);
      this.masterChain.pan.connect(splitter);
      splitter.connect(this.analyserL, 0);
      splitter.connect(this.analyserR, 1);
    }

    // Preload all needed buffers in parallel
    const urls = new Set<string>();
    for (const tr of session.tracks) {
      for (const cl of tr.clips) {
        if (cl.audio_url) urls.add(cl.audio_url);
      }
    }
    await Promise.all(Array.from(urls).map((u) => this.loadAudioBuffer(u)));

    // Rebuild / update track chains
    for (const tr of session.tracks) {
      if (!this.trackChains.has(tr.id)) {
        this.trackChains.set(tr.id, this.buildChain(ctx, this.masterChain.input));
      }
    }
    this.updateMixState(session);

    const startOffset = Math.max(0, fromSec);
    const now = ctx.currentTime + 0.03;
    this.playStartCtxTime = now;
    this.playStartOffsetSec = startOffset;
    this.isPlaying = true;

    let maxEnd = 0;
    for (const tr of session.tracks) {
      const chain = this.trackChains.get(tr.id);
      if (!chain) continue;
      for (const cl of tr.clips) {
        if (cl.mute || !cl.audio_url || cl.duration_sec <= 0.02) continue;
        const buf = this.buffers.get(cl.audio_url);
        if (!buf) continue;

        const clipEnd = cl.start_sec + cl.duration_sec;
        if (clipEnd > maxEnd) maxEnd = clipEnd;
        if (clipEnd <= startOffset) continue;

        const skipIntoClip = Math.max(0, startOffset - cl.start_sec);
        const when = now + Math.max(0, cl.start_sec - startOffset);
        const offsetInFile = Math.max(0, cl.offset_sec + skipIntoClip);
        const playDur = Math.max(0, cl.duration_sec - skipIntoClip);
        if (playDur <= 0.01 || offsetInFile >= buf.duration) continue;

        const src = ctx.createBufferSource();
        src.buffer = buf;
        const clipGain = ctx.createGain();
        const baseGain = dbToGain(cl.gain_db || 0);

        // Apply fade-in / fade-out envelope in timeline coordinates
        const fi = Math.min(cl.fade_in_sec || 0, cl.duration_sec * 0.9);
        const fo = Math.min(cl.fade_out_sec || 0, cl.duration_sec * 0.9);
        const relEnd = when + playDur;

        if (fi > 0.01 && skipIntoClip < fi) {
          const initialRatio = skipIntoClip / fi;
          clipGain.gain.setValueAtTime(baseGain * initialRatio, when);
          clipGain.gain.linearRampToValueAtTime(baseGain, when + (fi - skipIntoClip));
        } else {
          clipGain.gain.setValueAtTime(baseGain, when);
        }

        if (fo > 0.01) {
          const foStartInClip = cl.duration_sec - fo;
          if (skipIntoClip < foStartInClip) {
            const foWhen = when + (foStartInClip - skipIntoClip);
            clipGain.gain.setValueAtTime(baseGain, foWhen);
            clipGain.gain.linearRampToValueAtTime(0.0001, relEnd);
          } else {
            const remRatio = Math.max(0.0001, (cl.duration_sec - skipIntoClip) / fo);
            clipGain.gain.setValueAtTime(baseGain * remRatio, when);
            clipGain.gain.linearRampToValueAtTime(0.0001, relEnd);
          }
        }

        src.connect(clipGain);
        clipGain.connect(chain.input);
        src.start(when, offsetInFile, Math.min(playDur, buf.duration - offsetInFile));
        this.activeSources.push(src);
      }
    }

    const bufL = new Float32Array(128);
    const bufR = new Float32Array(128);
    const peakOf = (an: AnalyserNode | null, arr: Float32Array<ArrayBuffer>): number => {
      if (!an) return 0;
      an.getFloatTimeDomainData(arr);
      let pk = 0;
      for (let i = 0; i < arr.length; i++) {
        const a = Math.abs(arr[i]);
        if (a > pk) pk = a;
      }
      return Math.min(1, pk);
    };

    const tick = () => {
      if (!this.isPlaying || !this.ctx) return;
      const elapsed = Math.max(0, this.ctx.currentTime - this.playStartCtxTime);
      const cur = this.playStartOffsetSec + elapsed;
      const mL = peakOf(this.analyserL, bufL);
      const mR = peakOf(this.analyserR, bufR);

      if (opts.loop && opts.loopEnd > opts.loopStart + 0.25 && cur >= opts.loopEnd) {
        void this.play(session, opts.loopStart, opts);
        return;
      }
      if (!opts.loop && maxEnd > 0 && cur >= maxEnd + 0.15) {
        this.stop();
        opts.onEnded();
        return;
      }
      opts.onTick(cur, mL, mR);
      this.rafId = window.requestAnimationFrame(tick);
    };
    this.rafId = window.requestAnimationFrame(tick);
  }

  private stopSourcesOnly() {
    if (this.rafId !== null) {
      window.cancelAnimationFrame(this.rafId);
      this.rafId = null;
    }
    for (const src of this.activeSources) {
      try {
        src.stop();
        src.disconnect();
      } catch {
        // already stopped
      }
    }
    this.activeSources = [];
  }

  pause(): number {
    if (!this.isPlaying || !this.ctx) return this.playStartOffsetSec;
    const elapsed = Math.max(0, this.ctx.currentTime - this.playStartCtxTime);
    const pos = this.playStartOffsetSec + elapsed;
    this.isPlaying = false;
    this.stopSourcesOnly();
    return pos;
  }

  stop() {
    this.isPlaying = false;
    this.stopSourcesOnly();
  }

  dispose() {
    this.stop();
    if (this.ctx) {
      void this.ctx.close();
      this.ctx = null;
    }
    this.buffers.clear();
    this.trackChains.clear();
    this.masterChain = null;
  }
}
