import React, { useId, useMemo, useRef, useState } from 'react';
import * as stylex from '@stylexjs/stylex';
import { Button } from '@astryxdesign/core/Button';
import { Badge } from '@astryxdesign/core/Badge';
import { Eye, EyeOff, Plus, Sparkles, Trash2 } from 'lucide-react';
import { layoutStyles } from '../styles/layout.stylex';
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
      canvas: {
        ...(spec.canvas || DEFAULT_EMPTY_CANVAS),
        [field]: nextVal,
      },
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
        (idx === 0 ? defaultHeadline || 'Your Headline' : idx === 1 ? defaultSubtitle || 'Subtitle' : 'Text');
      updateLayer(idx, { text: restored });
    }
  };

  const removeLayer = (idx: number) => {
    const layers = (spec.text_layers || []).filter((_, i) => i !== idx);
    commitSpec({ ...spec, text_layers: layers });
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

  const removeRule = (idx: number) => {
    const rules = (spec.rules || []).filter((_, i) => i !== idx);
    commitSpec({ ...spec, rules });
  };

  const addRule = () => {
    const rules = [...(spec.rules || []), 'Keep focal subject unobstructed.'];
    commitSpec({ ...spec, rules });
  };

  const paletteSwatches = useMemo(
    () => extractAllHexes(spec.canvas?.color_palette),
    [spec.canvas?.color_palette],
  );

  return (
    <div className="studio-prompt-editor">
      <div {...stylex.props(layoutStyles.rowBetween)} style={{ gap: '8px', flexWrap: 'wrap' }}>
        <div {...stylex.props(layoutStyles.rowWrap)} style={{ gap: '8px' }}>
          <span {...stylex.props(layoutStyles.fieldLabel)}>
            Dynamic Thumbnail Layout &amp; Style Spec
          </span>
          <div className="studio-prompt-mode-group" role="group" aria-label="Prompt editor mode">
            <button
              type="button"
              className="studio-prompt-mode-btn"
              aria-pressed={mode === 'visual'}
              onClick={() => setMode('visual')}
            >
              Visual Blocks
            </button>
            <button
              type="button"
              className="studio-prompt-mode-btn"
              aria-pressed={mode === 'raw'}
              onClick={() => setMode('raw')}
            >
              Raw Prompt
            </button>
          </div>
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
          style={{
            border: 'none',
            background: 'transparent',
            color: 'var(--accent)',
            cursor: 'pointer',
            fontSize: '11.5px',
            fontWeight: 600,
            padding: 0,
          }}
        >
          Insert Structured Template
        </button>
      </div>

      {mode === 'raw' ? (
        <div {...stylex.props(layoutStyles.field)}>
          <label htmlFor={`${uid}-raw`} {...stylex.props(layoutStyles.smallText)}>
            Raw prompt sent to Gemini. Follows [CANVAS &amp; PHOTO TREATMENT], [TEXT LAYERS], and [RULES] sections when structured.
          </label>
          <textarea
            id={`${uid}-raw`}
            className="studio-prompt-textarea"
            rows={12}
            value={value}
            onChange={(e) => onChange(e.target.value)}
            placeholder="Pick a preset above, click Draft Editable Prompt, or click Insert Structured Template..."
          />
        </div>
      ) : isEmpty ? (
        <div {...stylex.props(layoutStyles.infoBox)} style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
          <span style={{ fontSize: '12.5px' }}>
            No thumbnail layout draft yet
            {activePresetLabel ? ` for preset "${activePresetLabel}"` : ''}. Draft an AI-structured layout for this photo or start with editable blocks.
          </span>
          <div {...stylex.props(layoutStyles.rowWrap)}>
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
        <div {...stylex.props(layoutStyles.warnBox)} style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
          <div style={{ fontSize: '12.5px' }}>
            <strong>Unstructured prose prompt saved:</strong> Convert it into clean editable text &amp; style blocks
            {activePresetLabel ? ` matched to "${activePresetLabel}"` : ''}, or edit it directly in Raw Prompt mode.
          </div>
          <div {...stylex.props(layoutStyles.rowWrap)}>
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
            <Button
              variant="ghost"
              size="sm"
              label="Edit in Raw Prompt"
              onClick={() => setMode('raw')}
            />
          </div>
          <details style={{ fontSize: '11.5px', color: 'var(--text-muted)' }}>
            <summary style={{ cursor: 'pointer', fontWeight: 600 }}>Preview saved prompt text</summary>
            <p style={{ margin: '6px 0 0', whiteSpace: 'pre-wrap', lineHeight: 1.45 }}>{value}</p>
          </details>
        </div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
          {/* 1. TEXT LAYERS (Primary user editing target) */}
          <fieldset className="studio-prompt-section">
            <legend className="studio-prompt-legend">Text on Thumbnail (Layers)</legend>
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              {(spec.text_layers || []).map((layer, idx) => {
                const isHidden = /^none$/i.test((layer.text || '').trim()) || !layer.text.trim();
                const hex = extractFirstHex(layer.color);
                return (
                  <div
                    key={idx}
                    className={`studio-prompt-layer-card${isHidden ? ' studio-prompt-layer-hidden' : ''}`}
                  >
                    <div {...stylex.props(layoutStyles.rowBetween)} style={{ gap: '8px', flexWrap: 'wrap' }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: '6px', flex: '1 1 200px' }}>
                        <Badge variant={isHidden ? 'neutral' : 'info'} label={`#${idx + 1}`} />
                        <input
                          id={`${uid}-role-${idx}`}
                          aria-label={`Layer ${idx + 1} role`}
                          type="text"
                          value={layer.role}
                          onChange={(e) => updateLayer(idx, { role: e.target.value })}
                          placeholder="MAIN HEADLINE"
                          style={{ fontWeight: 700, fontSize: '12px', textTransform: 'uppercase' }}
                        />
                      </div>
                      <div style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                        <button
                          type="button"
                          aria-pressed={!isHidden}
                          onClick={() => toggleLayerVisible(idx, isHidden)}
                          className="studio-prompt-icon-btn"
                          title={isHidden ? 'Show this text layer on thumbnail' : 'Hide this text layer (NONE)'}
                        >
                          {isHidden ? <EyeOff size={13} /> : <Eye size={13} />}
                          <span>{isHidden ? 'Hidden' : 'Visible'}</span>
                        </button>
                        <button
                          type="button"
                          aria-label={`Remove layer ${layer.role || idx + 1}`}
                          onClick={() => removeLayer(idx)}
                          className="studio-prompt-icon-btn studio-prompt-danger-btn"
                          title="Delete text layer"
                        >
                          <Trash2 size={13} />
                        </button>
                      </div>
                    </div>

                    <div {...stylex.props(layoutStyles.field)}>
                      <label htmlFor={`${uid}-text-${idx}`} className="studio-prompt-sublabel">
                        Displayed Text (set NONE to keep textless)
                      </label>
                      <input
                        id={`${uid}-text-${idx}`}
                        type="text"
                        value={layer.text}
                        onChange={(e) => updateLayer(idx, { text: e.target.value })}
                        placeholder='Exact wording on thumbnail (or NONE)'
                        style={{ fontWeight: 600 }}
                      />
                    </div>

                    <div className="studio-prompt-grid2">
                      <div {...stylex.props(layoutStyles.field)}>
                        <label htmlFor={`${uid}-pos-${idx}`} className="studio-prompt-sublabel">
                          Position (1280×720)
                        </label>
                        <input
                          id={`${uid}-pos-${idx}`}
                          type="text"
                          value={layer.position}
                          onChange={(e) => updateLayer(idx, { position: e.target.value })}
                          placeholder="e.g. Bottom-center (y:650px), centered"
                        />
                      </div>

                      <div {...stylex.props(layoutStyles.field)}>
                        <label htmlFor={`${uid}-font-${idx}`} className="studio-prompt-sublabel">
                          Font, Size &amp; Tracking
                        </label>
                        <input
                          id={`${uid}-font-${idx}`}
                          type="text"
                          value={layer.font || ''}
                          onChange={(e) => updateLayer(idx, { font: e.target.value })}
                          placeholder="e.g. Cormorant Garamond, 96px, regular, +0.05em"
                        />
                      </div>

                      <div {...stylex.props(layoutStyles.field)}>
                        <label htmlFor={`${uid}-color-${idx}`} className="studio-prompt-sublabel">
                          Text Color &amp; Opacity
                        </label>
                        <div className="studio-prompt-color-row">
                          <input
                            type="color"
                            aria-label={`Pick color for ${layer.role || `layer ${idx + 1}`}`}
                            className="studio-prompt-color-picker"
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

                      <div {...stylex.props(layoutStyles.field)}>
                        <label htmlFor={`${uid}-fx-${idx}`} className="studio-prompt-sublabel">
                          Effects / Shadow
                        </label>
                        <input
                          id={`${uid}-fx-${idx}`}
                          type="text"
                          value={layer.effects || ''}
                          onChange={(e) => updateLayer(idx, { effects: e.target.value })}
                          placeholder="e.g. Drop shadow 0 2px 6px rgba(0,0,0,0.75) or None"
                        />
                      </div>
                    </div>
                  </div>
                );
              })}

              <div>
                <Button
                  variant="ghost"
                  size="sm"
                  label="Add Text Layer"
                  icon={<Plus size={12} />}
                  onClick={addLayer}
                />
              </div>
            </div>
          </fieldset>

          {/* 2. CANVAS & PHOTO TREATMENT */}
          <fieldset className="studio-prompt-section">
            <legend className="studio-prompt-legend">Photo &amp; Style Treatment</legend>
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              <div {...stylex.props(layoutStyles.field)}>
                <label htmlFor={`${uid}-focal`} className="studio-prompt-sublabel">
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
              <div {...stylex.props(layoutStyles.field)}>
                <label htmlFor={`${uid}-lighting`} className="studio-prompt-sublabel">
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
              <div {...stylex.props(layoutStyles.field)}>
                <div {...stylex.props(layoutStyles.rowBetween)}>
                  <label htmlFor={`${uid}-palette`} className="studio-prompt-sublabel">
                    Color Palette
                  </label>
                  {paletteSwatches.length > 0 && (
                    <div style={{ display: 'inline-flex', alignItems: 'center', gap: '4px' }}>
                      {paletteSwatches.map((hex) => (
                        <span
                          key={hex}
                          title={hex}
                          className="studio-prompt-swatch"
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

          {/* 3. RULES */}
          <fieldset className="studio-prompt-section">
            <legend className="studio-prompt-legend">Rules &amp; Guardrails</legend>
            <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
              {(spec.rules || []).map((rule, idx) => (
                <div key={idx} style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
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
                    onClick={() => removeRule(idx)}
                    className="studio-prompt-icon-btn studio-prompt-danger-btn"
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
                  onClick={addRule}
                />
              </div>
            </div>
          </fieldset>
        </div>
      )}
    </div>
  );
});
