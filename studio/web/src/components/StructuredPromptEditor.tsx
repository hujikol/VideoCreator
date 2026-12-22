import React, { useId, useMemo, useRef, useState } from 'react';
import { Eye, EyeOff, Plus, Sparkles, Trash2 } from 'lucide-react';
import { Badge, Button, SegmentedControl } from './ui';
import {
  buildStructuredArtPromptTemplate,
  createDefaultStructuredSpec,
  extractAllHexes,
  extractFirstHex,
  parseStructuredThumbnailPrompt,
  serializeStructuredThumbnailPrompt,
} from '../utils/thumbnailPrompt';
import type { DynamicPromptCanvas, DynamicPromptSpec, DynamicPromptTextLayer } from '../types';

type EditorMode = 'visual' | 'raw';

const DEFAULT_EMPTY_CANVAS: DynamicPromptCanvas = {
  focal_subject: '',
  lighting_and_shading: '',
  color_palette: '',
};

const iconBtnCls =
  'inline-flex cursor-pointer items-center gap-1 rounded-md border border-border bg-surface-2 px-2 py-1 text-[11px] font-semibold text-ink hover:bg-surface-3';

export const StructuredPromptEditor = React.memo(function StructuredPromptEditor({
  value,
  onChange,
  defaultHeadline,
  defaultSubtitle,
  defaultBrand,
  activePresetLabel,
  isDrafting,
  onDraftStructured,
}: {
  value: string;
  onChange: (nextPrompt: string) => void;
  defaultHeadline?: string;
  defaultSubtitle?: string;
  defaultBrand?: string;
  activePresetLabel?: string;
  isDrafting?: boolean;
  onDraftStructured?: () => void;
}) {
  const uid = useId();
  const [mode, setMode] = useState<EditorMode>('visual');
  const lastNonEmptyTextRef = useRef<Record<number, string>>({});

  const parsed = useMemo(() => parseStructuredThumbnailPrompt(value), [value]);
  const spec = parsed.spec;
  const isEmpty = value.trim() === '';
  const isLegacyProse = !isEmpty && !parsed.isStructured;

  const commitSpec = (nextSpec: DynamicPromptSpec) => {
    onChange(serializeStructuredThumbnailPrompt(nextSpec));
  };

  const updateCanvasField = (field: keyof DynamicPromptCanvas, nextVal: string) => {
    commitSpec({
      ...spec,
      canvas: { ...(spec.canvas || DEFAULT_EMPTY_CANVAS), [field]: nextVal },
    });
  };

  const updateLayer = (idx: number, patch: Partial<DynamicPromptTextLayer>) => {
    const layers = [...(spec.text_layers || [])];
    layers[idx] = { ...layers[idx], ...patch };
    commitSpec({ ...spec, text_layers: layers });
  };

  const toggleLayerVisible = (idx: number, visible: boolean) => {
    const layers = [...(spec.text_layers || [])];
    const cur = layers[idx];
    if (!cur) return;
    if (!visible) {
      if (cur.text && !/^none$/i.test(cur.text.trim())) {
        lastNonEmptyTextRef.current[idx] = cur.text;
      }
      updateLayer(idx, { text: 'NONE' });
    } else {
      const restored =
        lastNonEmptyTextRef.current[idx] ||
        (idx === 0
          ? defaultHeadline || 'Your Headline'
          : idx === 1
            ? defaultSubtitle || 'Subtitle'
            : 'Text');
      updateLayer(idx, { text: restored });
    }
  };

  const removeLayer = (idx: number) => {
    commitSpec({
      ...spec,
      text_layers: (spec.text_layers || []).filter((_, i) => i !== idx),
    });
  };

  const addLayer = () => {
    const layers = [...(spec.text_layers || [])];
    layers.push({
      role: layers.length === 0 ? 'MAIN HEADLINE' : `LAYER ${layers.length + 1}`,
      text: layers.length === 0 ? defaultHeadline || '{{HEADLINE}}' : 'New text',
      position: 'Open negative space away from focal subject',
      font: 'Cormorant Garamond, 42px, regular',
      color: '#F7F3EA, 100%',
      effects: 'Subtle shadow 0 2px 6px rgba(0,0,0,0.6)',
    });
    commitSpec({ ...spec, text_layers: layers });
  };

  const updateRule = (idx: number, nextVal: string) => {
    const rules = [...(spec.rules || [])];
    rules[idx] = nextVal;
    commitSpec({ ...spec, rules });
  };

  const paletteSwatches = useMemo(
    () => extractAllHexes(spec.canvas?.color_palette),
    [spec.canvas?.color_palette],
  );

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs font-semibold text-ink-muted">
            Dynamic Thumbnail Layout &amp; Style Spec
          </span>
          <SegmentedControl
            ariaLabel="Prompt editor mode"
            value={mode}
            onChange={setMode}
            layoutId={`${uid}-mode`}
            options={[
              { id: 'visual', label: 'Visual Blocks' },
              { id: 'raw', label: 'Raw Prompt' },
            ]}
          />
        </div>
        <button
          type="button"
          onClick={() => {
            onChange(
              buildStructuredArtPromptTemplate({
                headline: defaultHeadline,
                subtitle: defaultSubtitle,
                brand: defaultBrand,
              }),
            );
            setMode('visual');
          }}
          className="cursor-pointer border-0 bg-transparent p-0 text-xs font-semibold text-info hover:underline"
        >
          Insert Structured Template
        </button>
      </div>

      {mode === 'raw' ? (
        <div className="flex flex-col gap-1.5">
          <label htmlFor={`${uid}-raw`} className="text-xs text-ink-muted">
            Raw prompt sent to Gemini. Follows [CANVAS &amp; PHOTO TREATMENT], [TEXT LAYERS], and [RULES] sections when structured.
          </label>
          <textarea
            id={`${uid}-raw`}
            rows={14}
            value={value}
            onChange={(e) => onChange(e.target.value)}
            placeholder="Pick a preset, click Draft Editable Prompt, or click Insert Structured Template..."
            className="font-mono text-xs leading-relaxed"
          />
        </div>
      ) : isEmpty ? (
        <div className="flex flex-col gap-2 rounded-lg border border-info/40 bg-info-bg p-3 text-xs">
          <span>
            No thumbnail layout draft yet
            {activePresetLabel ? ` for preset "${activePresetLabel}"` : ''}. Draft an AI-structured layout for this photo or start with editable blocks.
          </span>
          <div className="flex flex-wrap items-center gap-2">
            {onDraftStructured && (
              <Button
                variant="secondary"
                size="sm"
                label={isDrafting ? 'Drafting...' : 'Draft Editable Prompt'}
                icon={<Sparkles size={12} />}
                isLoading={Boolean(isDrafting)}
                onClick={onDraftStructured}
              />
            )}
            <Button
              variant="ghost"
              size="sm"
              label="Start with Empty Visual Blocks"
              onClick={() =>
                commitSpec(
                  createDefaultStructuredSpec({
                    headline: defaultHeadline,
                    subtitle: defaultSubtitle,
                    brand: defaultBrand,
                  }),
                )
              }
            />
          </div>
        </div>
      ) : isLegacyProse ? (
        <div className="flex flex-col gap-2 rounded-lg border border-warn/40 bg-warn-bg p-3 text-xs">
          <div>
            <strong>Unstructured prose prompt saved:</strong> Convert it into editable text &amp; style blocks
            {activePresetLabel ? ` matched to "${activePresetLabel}"` : ''}, or edit in Raw Prompt mode.
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {onDraftStructured && (
              <Button
                variant="secondary"
                size="sm"
                label={isDrafting ? 'Restructuring...' : 'Restructure with AI'}
                icon={<Sparkles size={12} />}
                isLoading={Boolean(isDrafting)}
                onClick={onDraftStructured}
              />
            )}
            <Button variant="ghost" size="sm" label="Edit in Raw Prompt" onClick={() => setMode('raw')} />
          </div>
          <details className="text-[11.5px] text-ink-muted">
            <summary className="cursor-pointer font-semibold">Preview saved prompt text</summary>
            <p className="mt-1.5 whitespace-pre-wrap leading-relaxed">{value}</p>
          </details>
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          <fieldset className="rounded-lg border border-border bg-surface-2/60 p-3">
            <legend className="px-1.5 text-xs font-bold text-ink">Text on Thumbnail (Layers)</legend>
            <div className="flex flex-col gap-2.5">
              {(spec.text_layers || []).map((layer, idx) => {
                const isHidden = /^none$/i.test((layer.text || '').trim()) || !layer.text.trim();
                const hex = extractFirstHex(layer.color);
                return (
                  <div
                    key={idx}
                    className={`flex flex-col gap-2 rounded-lg border border-border bg-surface p-3 ${
                      isHidden ? 'opacity-65' : ''
                    }`}
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex flex-1 items-center gap-2 min-w-[200px]">
                        <Badge variant={isHidden ? 'neutral' : 'info'} label={`#${idx + 1}`} />
                        <input
                          id={`${uid}-role-${idx}`}
                          aria-label={`Layer ${idx + 1} role`}
                          type="text"
                          value={layer.role}
                          onChange={(e) => updateLayer(idx, { role: e.target.value })}
                          placeholder="MAIN HEADLINE"
                          className="text-xs font-bold uppercase"
                        />
                      </div>
                      <div className="flex items-center gap-1.5">
                        <button
                          type="button"
                          aria-pressed={!isHidden}
                          onClick={() => toggleLayerVisible(idx, isHidden)}
                          className={iconBtnCls}
                          title={isHidden ? 'Show this text layer' : 'Hide this text layer (NONE)'}
                        >
                          {isHidden ? <EyeOff size={13} /> : <Eye size={13} />}
                          <span>{isHidden ? 'Hidden' : 'Visible'}</span>
                        </button>
                        <button
                          type="button"
                          aria-label={`Remove layer ${layer.role || idx + 1}`}
                          onClick={() => removeLayer(idx)}
                          className={`${iconBtnCls} text-err`}
                          title="Delete text layer"
                        >
                          <Trash2 size={13} />
                        </button>
                      </div>
                    </div>

                    <div className="flex flex-col gap-1">
                      <label htmlFor={`${uid}-text-${idx}`} className="text-[11px] font-semibold text-ink-muted">
                        Displayed Text (set NONE to keep textless)
                      </label>
                      <input
                        id={`${uid}-text-${idx}`}
                        type="text"
                        value={layer.text}
                        onChange={(e) => updateLayer(idx, { text: e.target.value })}
                        placeholder="Exact wording on thumbnail (or NONE)"
                        className="font-semibold"
                      />
                    </div>

                    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                      <div className="flex flex-col gap-1">
                        <label htmlFor={`${uid}-pos-${idx}`} className="text-[11px] font-semibold text-ink-muted">
                          Position (1280×720)
                        </label>
                        <input
                          id={`${uid}-pos-${idx}`}
                          type="text"
                          value={layer.position}
                          onChange={(e) => updateLayer(idx, { position: e.target.value })}
                          placeholder="e.g. Bottom-center (y:650px)"
                        />
                      </div>

                      <div className="flex flex-col gap-1">
                        <label htmlFor={`${uid}-font-${idx}`} className="text-[11px] font-semibold text-ink-muted">
                          Font, Size &amp; Tracking
                        </label>
                        <input
                          id={`${uid}-font-${idx}`}
                          type="text"
                          value={layer.font || ''}
                          onChange={(e) => updateLayer(idx, { font: e.target.value })}
                          placeholder="e.g. Cormorant Garamond, 96px"
                        />
                      </div>

                      <div className="flex flex-col gap-1">
                        <label htmlFor={`${uid}-color-${idx}`} className="text-[11px] font-semibold text-ink-muted">
                          Text Color &amp; Opacity
                        </label>
                        <div className="flex items-center gap-1.5">
                          <input
                            type="color"
                            aria-label={`Pick color for ${layer.role || `layer ${idx + 1}`}`}
                            className="h-8 w-9 shrink-0 cursor-pointer rounded border border-border bg-surface p-0.5"
                            value={hex || '#F7F3EA'}
                            onChange={(e) => {
                              const nextHex = e.target.value.toUpperCase();
                              const cur = layer.color || '';
                              const nextColor = hex
                                ? cur.replace(/#[0-9a-fA-F]{6}\b/, nextHex)
                                : cur
                                  ? `${nextHex}, ${cur}`
                                  : `${nextHex}, 100%`;
                              updateLayer(idx, { color: nextColor });
                            }}
                          />
                          <input
                            id={`${uid}-color-${idx}`}
                            type="text"
                            value={layer.color || ''}
                            onChange={(e) => updateLayer(idx, { color: e.target.value })}
                            placeholder="e.g. #F5F0E6, 100%"
                          />
                        </div>
                      </div>

                      <div className="flex flex-col gap-1">
                        <label htmlFor={`${uid}-fx-${idx}`} className="text-[11px] font-semibold text-ink-muted">
                          Effects / Shadow
                        </label>
                        <input
                          id={`${uid}-fx-${idx}`}
                          type="text"
                          value={layer.effects || ''}
                          onChange={(e) => updateLayer(idx, { effects: e.target.value })}
                          placeholder="e.g. Drop shadow or None"
                        />
                      </div>
                    </div>
                  </div>
                );
              })}
              <div>
                <Button variant="ghost" size="sm" label="Add Text Layer" icon={<Plus size={12} />} onClick={addLayer} />
              </div>
            </div>
          </fieldset>

          <fieldset className="rounded-lg border border-border bg-surface-2/60 p-3">
            <legend className="px-1.5 text-xs font-bold text-ink">Photo &amp; Style Treatment</legend>
            <div className="flex flex-col gap-2">
              <div className="flex flex-col gap-1">
                <label htmlFor={`${uid}-focal`} className="text-[11px] font-semibold text-ink-muted">
                  Focal Subject &amp; Negative Space
                </label>
                <input
                  id={`${uid}-focal`}
                  type="text"
                  value={spec.canvas?.focal_subject || ''}
                  onChange={(e) => updateCanvasField('focal_subject', e.target.value)}
                  placeholder="Where the main subject sits and where open negative space is..."
                />
              </div>
              <div className="flex flex-col gap-1">
                <label htmlFor={`${uid}-lighting`} className="text-[11px] font-semibold text-ink-muted">
                  Lighting, Film Grain &amp; Shading
                </label>
                <input
                  id={`${uid}-lighting`}
                  type="text"
                  value={spec.canvas?.lighting_and_shading || ''}
                  onChange={(e) => updateCanvasField('lighting_and_shading', e.target.value)}
                  placeholder="Edge contrast scrim, warm bloom, 35mm grain..."
                />
              </div>
              <div className="flex flex-col gap-1">
                <div className="flex items-center justify-between gap-2">
                  <label htmlFor={`${uid}-palette`} className="text-[11px] font-semibold text-ink-muted">
                    Color Palette
                  </label>
                  {paletteSwatches.length > 0 && (
                    <div className="inline-flex items-center gap-1">
                      {paletteSwatches.map((hex) => (
                        <span
                          key={hex}
                          title={hex}
                          className="h-3.5 w-3.5 rounded-sm border border-border-strong"
                          style={{ backgroundColor: hex }}
                        />
                      ))}
                    </div>
                  )}
                </div>
                <input
                  id={`${uid}-palette`}
                  type="text"
                  value={spec.canvas?.color_palette || ''}
                  onChange={(e) => updateCanvasField('color_palette', e.target.value)}
                  placeholder="Primary ink hex, muted ink hex, accent highlight hex..."
                />
              </div>
            </div>
          </fieldset>

          <fieldset className="rounded-lg border border-border bg-surface-2/60 p-3">
            <legend className="px-1.5 text-xs font-bold text-ink">Rules &amp; Guardrails</legend>
            <div className="flex flex-col gap-1.5">
              {(spec.rules || []).map((rule, idx) => (
                <div key={idx} className="flex items-center gap-1.5">
                  <input
                    id={`${uid}-rule-${idx}`}
                    aria-label={`Rule ${idx + 1}`}
                    type="text"
                    value={rule}
                    onChange={(e) => updateRule(idx, e.target.value)}
                  />
                  <button
                    type="button"
                    aria-label={`Remove rule ${idx + 1}`}
                    onClick={() =>
                      commitSpec({ ...spec, rules: (spec.rules || []).filter((_, i) => i !== idx) })
                    }
                    className={`${iconBtnCls} text-err`}
                    title="Delete rule"
                  >
                    <Trash2 size={13} />
                  </button>
                </div>
              ))}
              <div>
                <Button
                  variant="ghost"
                  size="sm"
                  label="Add Rule"
                  icon={<Plus size={12} />}
                  onClick={() =>
                    commitSpec({
                      ...spec,
                      rules: [...(spec.rules || []), 'Keep focal subject unobstructed.'],
                    })
                  }
                />
              </div>
            </div>
          </fieldset>
        </div>
      )}
    </div>
  );
});
