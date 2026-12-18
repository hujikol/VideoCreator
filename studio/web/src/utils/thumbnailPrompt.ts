import type {
  DynamicPromptCanvas,
  DynamicPromptSpec,
  DynamicPromptTextLayer,
} from '../types';

export interface ParsedThumbnailPrompt {
  isStructured: boolean;
  spec: DynamicPromptSpec;
}

const DEFAULT_RULES = [
  'Delete any numbered layer or set Text: NONE to hide it on the rendered thumbnail.',
  'No duration badges or runtime pills ("1 HOUR", "60 MIN") unless explicitly added to [TEXT LAYERS].',
];

function cleanField(val?: string): string {
  return (val || '').replace(/\s+/g, ' ').trim();
}

function unquoteLayerText(raw: string): string {
  const s = cleanField(raw);
  if (!s || /^none$/i.test(s)) return 'NONE';
  if (s.length >= 2 && s.startsWith('"') && s.endsWith('"')) {
    return s.slice(1, -1).replace(/\\"/g, '"').replace(/\\\\/g, '\\');
  }
  return s;
}

function formatLayerTextValue(raw?: string): string {
  const s = cleanField(raw);
  if (!s || /^none$/i.test(s)) return 'NONE';
  const escaped = s.replace(/\\/g, '\\\\').replace(/"/g, '\\"');
  return `"${escaped}"`;
}

/**
 * Splits a legacy combined `- Style:` line into atomic Font / Color / Effects fields so older
 * structured presets render cleanly inside the Visual Blocks editor.
 */
function splitLegacyStyle(styleStr: string): {
  font: string;
  color: string;
  effects: string;
} {
  const s = cleanField(styleStr);
  if (!s) {
    return { font: '', color: '#F7F3EA, 100%', effects: 'None' };
  }
  const parts = s.split(',').map((p) => p.trim()).filter(Boolean);
  const fontParts: string[] = [];
  const colorParts: string[] = [];
  const effectParts: string[] = [];

  for (const part of parts) {
    if (/#[0-9a-fA-F]{3,8}\b/.test(part) || /\bopacity\b/i.test(part) || /%$/.test(part)) {
      colorParts.push(part);
    } else if (/\b(shadow|glow|scrim|outline|stroke|blur|vignette|none)\b/i.test(part)) {
      effectParts.push(part);
    } else {
      fontParts.push(part);
    }
  }

  return {
    font: fontParts.join(', ') || s,
    color: colorParts.join(', ') || '#F7F3EA, 100%',
    effects: effectParts.join(', ') || 'None',
  };
}

export function extractAllHexes(input?: string): string[] {
  if (!input) return [];
  const matches = input.match(/#[0-9a-fA-F]{6}\b/g);
  if (!matches) return [];
  return Array.from(new Set(matches.map((m) => m.toUpperCase())));
}

export function extractFirstHex(input?: string): string | null {
  const m = (input || '').match(/#[0-9a-fA-F]{6}\b/);
  return m ? m[0].toUpperCase() : null;
}

export function createDefaultStructuredSpec(opts?: {
  headline?: string;
  subtitle?: string;
  brand?: string;
}): DynamicPromptSpec {
  const headline = cleanField(opts?.headline) || '{{HEADLINE}}';
  const subtitle = cleanField(opts?.subtitle) || '{{SUBTITLE}}';
  const brand = cleanField(opts?.brand) || '{{BRAND}}';
  return {
    canvas: {
      focal_subject: 'Keep centerpiece clear; place text only inside quiet negative space',
      lighting_and_shading:
        'Subtle radial contrast scrim behind text + gentle 35mm film grain (no dark bars)',
      color_palette: 'Warm cream (#F7F3EA) primary ink, muted champagne (#D8CFC0) micro-labels',
    },
    text_layers: [
      {
        role: 'TOP BRAND LABEL',
        text: (brand === '{{BRAND}}' ? 'SILVER SPOON MUSIC' : brand).toUpperCase(),
        position: 'Top-center safe margin (y:28px), centered at the top edge',
        font: 'Courier Prime, 12px, regular, uppercase, +0.12em',
        color: '#F5F2EB, 60%',
        effects: 'Subtle shadow 0 1px 4px rgba(0,0,0,0.55)',
      },
      {
        role: 'MAIN HEADLINE',
        text: headline,
        position: 'Top-left safe zone (x:72px, y:68px), left-aligned',
        font: 'Cormorant Garamond, 96px, regular, editorial serif',
        color: '#F7F3EA, 100%',
        effects: 'Soft diffuse shadow 0 4px 16px rgba(0,0,0,0.55)',
      },
      {
        role: 'SUBTITLE',
        text: subtitle,
        position: 'Directly beneath Main Headline (16px gap)',
        font: 'Inter, 18px, regular, +0.14em',
        color: '#F7F3EA, 85%',
        effects: 'Subtle shadow 0 2px 6px rgba(0,0,0,0.5)',
      },
    ],
    rules: [...DEFAULT_RULES],
  };
}

export function serializeStructuredThumbnailPrompt(spec: DynamicPromptSpec): string {
  const lines: string[] = [];
  const c = spec.canvas;
  const focal = cleanField(c?.focal_subject);
  const lighting = cleanField(c?.lighting_and_shading);
  const palette = cleanField(c?.color_palette);

  if (focal || lighting || palette) {
    lines.push('[CANVAS & PHOTO TREATMENT]');
    if (focal) lines.push(`- Focal Subject: ${focal}`);
    if (lighting) lines.push(`- Lighting & Shading: ${lighting}`);
    if (palette) lines.push(`- Color Palette: ${palette}`);
  }

  const validLayers = (spec.text_layers || []).filter(
    (l) =>
      cleanField(l.role) ||
      cleanField(l.text) ||
      cleanField(l.position) ||
      cleanField(l.font) ||
      cleanField(l.color) ||
      cleanField(l.effects) ||
      cleanField(l.style),
  );

  if (validLayers.length > 0) {
    if (lines.length > 0) lines.push('');
    lines.push('[TEXT LAYERS]');
    validLayers.forEach((l, idx) => {
      const role = cleanField(l.role).toUpperCase() || `LAYER ${idx + 1}`;
      const pos = cleanField(l.position) || 'Open negative space away from the focal subject';
      const fontVal = cleanField(l.font) || 'Editorial serif, crisp display weight';
      const colorVal = cleanField(l.color) || '#F7F3EA, 100%';
      const effectsVal = cleanField(l.effects) || 'None';

      lines.push(`${idx + 1}. ${role}`);
      lines.push(`   - Text: ${formatLayerTextValue(l.text)}`);
      lines.push(`   - Position: ${pos}`);
      lines.push(`   - Font: ${fontVal}`);
      lines.push(`   - Color: ${colorVal}`);
      lines.push(`   - Effects: ${effectsVal}`);
      if (idx < validLayers.length - 1) lines.push('');
    });
  }

  const cleanRules = (spec.rules || []).map(cleanField).filter(Boolean);
  const rulesToWrite =
    cleanRules.length > 0
      ? cleanRules
      : ['No duration badges or runtime pills ("1 HOUR", "60 MIN") unless explicitly listed in [TEXT LAYERS].'];

  if (lines.length > 0) lines.push('');
  lines.push('[RULES]');
  for (const r of rulesToWrite) {
    lines.push(`- ${r}`);
  }
  return lines.join('\n').trim();
}

export function buildStructuredArtPromptTemplate(opts?: {
  headline?: string;
  subtitle?: string;
  brand?: string;
}): string {
  return serializeStructuredThumbnailPrompt(createDefaultStructuredSpec(opts));
}

export function parseStructuredThumbnailPrompt(raw: string): ParsedThumbnailPrompt {
  const trimmed = (raw || '').trim();
  const emptySpec: DynamicPromptSpec = {
    canvas: { focal_subject: '', lighting_and_shading: '', color_palette: '' },
    text_layers: [],
    rules: [],
  };
  if (!trimmed) {
    return { isStructured: false, spec: emptySpec };
  }

  const hasHeader =
    /\[CANVAS & PHOTO TREATMENT\]/i.test(trimmed) ||
    /\[TEXT LAYERS\]/i.test(trimmed) ||
    /\[RULES\]/i.test(trimmed);

  if (!hasHeader) {
    return { isStructured: false, spec: emptySpec };
  }

  const canvas: DynamicPromptCanvas = {
    focal_subject: '',
    lighting_and_shading: '',
    color_palette: '',
  };
  const layers: DynamicPromptTextLayer[] = [];
  const rules: string[] = [];

  type Section = '' | 'canvas' | 'layers' | 'rules';
  let section: Section = '';
  let currentLayer: (DynamicPromptTextLayer & { _hasAtomic?: boolean }) | null = null;

  const flushLayer = () => {
    if (!currentLayer) return;
    if (!currentLayer._hasAtomic && currentLayer.style) {
      const split = splitLegacyStyle(currentLayer.style);
      currentLayer.font = split.font;
      currentLayer.color = split.color;
      currentLayer.effects = split.effects;
    }
    delete currentLayer._hasAtomic;
    layers.push(currentLayer);
    currentLayer = null;
  };

  for (const rawLine of trimmed.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;

    if (/^\[CANVAS\s*&\s*PHOTO\s*TREATMENT\]$/i.test(line)) {
      flushLayer();
      section = 'canvas';
      continue;
    }
    if (/^\[TEXT\s*LAYERS\]$/i.test(line)) {
      flushLayer();
      section = 'layers';
      continue;
    }
    if (/^\[RULES\]$/i.test(line)) {
      flushLayer();
      section = 'rules';
      continue;
    }

    if (section === 'canvas') {
      const m = line.match(/^-?\s*([^:]+):\s*(.*)$/);
      if (m) {
        const key = m[1].trim().toLowerCase();
        const val = m[2].trim();
        if (key.includes('focal')) canvas.focal_subject = val;
        else if (key.includes('light') || key.includes('shad')) canvas.lighting_and_shading = val;
        else if (key.includes('color') || key.includes('palette')) canvas.color_palette = val;
      }
      continue;
    }

    if (section === 'layers') {
      const hdr = line.match(/^\d+\.\s*(.+)$/);
      if (hdr) {
        flushLayer();
        currentLayer = {
          role: hdr[1].trim(),
          text: '',
          position: '',
          font: '',
          color: '',
          effects: '',
        };
        continue;
      }
      const field = line.match(/^-?\s*(Text|Position|Font|Color|Effects|Style):\s*(.*)$/i);
      if (field && currentLayer) {
        const k = field[1].toLowerCase();
        const v = field[2].trim();
        if (k === 'text') currentLayer.text = unquoteLayerText(v);
        else if (k === 'position') currentLayer.position = v;
        else if (k === 'font') {
          currentLayer.font = v;
          currentLayer._hasAtomic = true;
        } else if (k === 'color') {
          currentLayer.color = v;
          currentLayer._hasAtomic = true;
        } else if (k === 'effects') {
          currentLayer.effects = v;
          currentLayer._hasAtomic = true;
        } else if (k === 'style') {
          currentLayer.style = v;
        }
      }
      continue;
    }

    if (section === 'rules') {
      const r = line.replace(/^-\s*/, '').trim();
      if (r) rules.push(r);
    }
  }
  flushLayer();

  return {
    isStructured:
      Boolean(canvas.focal_subject || canvas.lighting_and_shading || canvas.color_palette) ||
      layers.length > 0 ||
      rules.length > 0,
    spec: { canvas, text_layers: layers, rules },
  };
}

export function syncStructuredPromptTexts(
  rawPrompt: string,
  nextHeadline: string,
  nextSubtitle: string,
  prevHeadline?: string,
  prevSubtitle?: string,
): string {
  const parsed = parseStructuredThumbnailPrompt(rawPrompt);
  if (!parsed.isStructured) {
    return rawPrompt;
  }
  const cleanH = cleanField(nextHeadline);
  const cleanS = cleanField(nextSubtitle);
  const prevH = cleanField(prevHeadline);
  const prevS = cleanField(prevSubtitle);

  const layers = (parsed.spec.text_layers || []).map((layer) => {
    const role = cleanField(layer.role).toUpperCase();
    const curText = cleanField(layer.text);
    const isHidden = !curText || /^none$/i.test(curText);
    if (role.includes('HEADLINE') || role === 'MAIN TITLE' || role === 'TITLE') {
      if (
        cleanH &&
        (!isHidden ||
          curText === '{{HEADLINE}}' ||
          (prevH && curText.toLowerCase() === prevH.toLowerCase()))
      ) {
        return { ...layer, text: cleanH };
      }
      return layer;
    }
    if (role.includes('SUBTITLE') || role.includes('SECONDARY')) {
      if (
        !isHidden ||
        curText === '{{SUBTITLE}}' ||
        (prevS && curText.toLowerCase() === prevS.toLowerCase())
      ) {
        return { ...layer, text: cleanS || 'NONE' };
      }
      return layer;
    }
    return layer;
  });

  return serializeStructuredThumbnailPrompt({
    ...parsed.spec,
    text_layers: layers,
  });
}
