import React, { useEffect, useRef } from 'react';

export const WaveformCanvas = React.memo(function WaveformCanvas({
  peaks,
  widthPx,
  heightPx = 68,
  offsetSec = 0,
  durationSec = 1,
  sourceDurationSec = 1,
  fadeInSec = 0,
  fadeOutSec = 0,
}: {
  peaks: number[];
  widthPx: number;
  heightPx?: number;
  offsetSec?: number;
  durationSec?: number;
  sourceDurationSec?: number;
  fadeInSec?: number;
  fadeOutSec?: number;
}) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const w = Math.max(8, Math.round(widthPx));
    const h = Math.max(24, Math.round(heightPx));
    canvas.width = w * dpr;
    canvas.height = h * dpr;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);

    const mid = h / 2;
    ctx.strokeStyle = 'rgba(255,255,255,0.18)';
    ctx.lineWidth = 1;
    ctx.beginPath();
    ctx.moveTo(0, mid);
    ctx.lineTo(w, mid);
    ctx.stroke();

    const totalSrc = Math.max(0.1, sourceDurationSec || durationSec || 1);
    const startFrac = Math.max(0, Math.min(1, offsetSec / totalSrc));
    const endFrac = Math.max(startFrac, Math.min(1, (offsetSec + durationSec) / totalSrc));

    if (peaks && peaks.length > 0) {
      ctx.fillStyle = 'rgba(255, 255, 255, 0.86)';
      const barStep = 2;
      for (let x = 0; x < w; x += barStep) {
        const u = startFrac + (x / w) * (endFrac - startFrac);
        const idx = Math.min(peaks.length - 1, Math.max(0, Math.floor(u * peaks.length)));
        const amp = Math.max(0.04, Math.min(1, peaks[idx] || 0));
        const barH = Math.max(2, amp * (h - 8));
        ctx.fillRect(x, mid - barH / 2, 1.5, barH);
      }
    }

    // Fade-in & fade-out curve shading
    if (fadeInSec > 0.02 && durationSec > 0.05) {
      const fiPx = Math.min(w, (fadeInSec / durationSec) * w);
      ctx.fillStyle = 'rgba(0, 0, 0, 0.34)';
      ctx.beginPath();
      ctx.moveTo(0, 0);
      ctx.lineTo(fiPx, 0);
      ctx.lineTo(0, h);
      ctx.closePath();
      ctx.fill();
    }
    if (fadeOutSec > 0.02 && durationSec > 0.05) {
      const foPx = Math.min(w, (fadeOutSec / durationSec) * w);
      ctx.fillStyle = 'rgba(0, 0, 0, 0.34)';
      ctx.beginPath();
      ctx.moveTo(w - foPx, 0);
      ctx.lineTo(w, 0);
      ctx.lineTo(w, h);
      ctx.closePath();
      ctx.fill();
    }
  }, [peaks, widthPx, heightPx, offsetSec, durationSec, sourceDurationSec, fadeInSec, fadeOutSec]);

  return (
    <canvas
      ref={canvasRef}
      style={{
        display: 'block',
        inlineSize: '100%',
        blockSize: `${heightPx}px`,
        pointerEvents: 'none',
      }}
      aria-hidden="true"
    />
  );
});
