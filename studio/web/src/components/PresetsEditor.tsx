import React, { useEffect, useRef, useState } from 'react';
import { Badge, Button, Card } from './ui';
import {
  Image as ImageIcon,
  Plus,
  Save,
  Search,
  Sparkles,
  Tag,
  Trash2,
  Upload,
  Youtube,
} from 'lucide-react';
import { api, buildStructuredArtPromptTemplate, YT_TAGS_MAX, youtubeTagsCharCount } from '../api';
import { StepProgress, StepStatusPill } from './ProgressUI';
import type {
  LearnChannelResult,
  OperationStatus,
  SEOSkillPreset,
  ThumbnailPreset,
} from '../types';

export const PresetsTab = React.memo(function PresetsTab({
  thumbnailPresets,
  seoPresets,
  ops,
  onThumbnailPresetsChange,
  onSeoPresetsChange,
  onNotify,
}: {
  thumbnailPresets: ThumbnailPreset[];
  seoPresets: SEOSkillPreset[];
  ops: Record<string, OperationStatus>;
  onThumbnailPresetsChange: (next: ThumbnailPreset[]) => void;
  onSeoPresetsChange: (next: SEOSkillPreset[]) => void;
  onNotify: (msg: string, isErr?: boolean) => void;
}) {
  const [section, setSection] = useState<'thumbnail' | 'seo'>('thumbnail');
  const [channelUrl, setChannelUrl] = useState('');
  const [lastLearned, setLastLearned] = useState<LearnChannelResult | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  // Thumbnail Preset editor state
  const [thumbId, setThumbId] = useState('');
  const [thumbLabel, setThumbLabel] = useState('');
  const [thumbChannelUrl, setThumbChannelUrl] = useState('');
  const [thumbPrompt, setThumbPrompt] = useState('');
  const [thumbAllowPeople, setThumbAllowPeople] = useState(false);
  const [thumbRefs, setThumbRefs] = useState<string[]>([]);

  // SEO Skill Preset editor state
  const [seoId, setSeoId] = useState('');
  const [seoLabel, setSeoLabel] = useState('');
  const [seoChannelUrl, setSeoChannelUrl] = useState('');
  const [seoPrompt, setSeoPrompt] = useState('');
  const [seoTitleFormulas, setSeoTitleFormulas] = useState('');
  const [seoDescRules, setSeoDescRules] = useState('');
  const [seoTagStrategy, setSeoTagStrategy] = useState('');
  const [seoSeedTagsCSV, setSeoSeedTagsCSV] = useState('');
  const [seoHashtagsCSV, setSeoHashtagsCSV] = useState('');

  const creatingThumbRef = useRef(false);
  const creatingSeoRef = useRef(false);
  const thumbLoadedIdRef = useRef('');
  const seoLoadedIdRef = useRef('');

  const selectThumb = (p: ThumbnailPreset) => {
    creatingThumbRef.current = false;
    thumbLoadedIdRef.current = p.id;
    setThumbId(p.id);
    setThumbLabel(p.label);
    setThumbChannelUrl(p.channel_url || '');
    setThumbPrompt(p.prompt);
    setThumbAllowPeople(Boolean(p.allow_people));
    setThumbRefs(p.reference_images || []);
  };

  const newThumb = () => {
    creatingThumbRef.current = true;
    thumbLoadedIdRef.current = '';
    setThumbId('');
    setThumbLabel('');
    setThumbChannelUrl('');
    setThumbPrompt('');
    setThumbAllowPeople(false);
    setThumbRefs([]);
  };

  const selectSeo = (p: SEOSkillPreset) => {
    creatingSeoRef.current = false;
    seoLoadedIdRef.current = p.id;
    setSeoId(p.id);
    setSeoLabel(p.label);
    setSeoChannelUrl(p.channel_url || '');
    setSeoPrompt(p.prompt);
    setSeoTitleFormulas(p.title_formulas || '');
    setSeoDescRules(p.description_rules || '');
    setSeoTagStrategy(p.tag_strategy || '');
    setSeoSeedTagsCSV((p.seed_tags || []).join(', '));
    setSeoHashtagsCSV((p.hashtags || []).join(', '));
  };

  const newSeo = () => {
    creatingSeoRef.current = true;
    seoLoadedIdRef.current = '';
    setSeoId('');
    setSeoLabel('');
    setSeoChannelUrl('');
    setSeoPrompt('');
    setSeoTitleFormulas('');
    setSeoDescRules('');
    setSeoTagStrategy('');
    setSeoSeedTagsCSV('');
    setSeoHashtagsCSV('');
  };

  // Auto-select first preset only once on initial load when not creating a new preset.
  useEffect(() => {
    if (creatingThumbRef.current || thumbId || thumbLoadedIdRef.current || thumbnailPresets.length === 0) {
      return;
    }
    selectThumb(thumbnailPresets[0]);
  }, [thumbnailPresets, thumbId]);

  useEffect(() => {
    if (creatingSeoRef.current || seoId || seoLoadedIdRef.current || seoPresets.length === 0) {
      return;
    }
    selectSeo(seoPresets[0]);
  }, [seoPresets, seoId]);

  const handleAnalyzeChannel = async () => {
    if (!channelUrl.trim()) {
      onNotify('Paste a YouTube channel URL (e.g. https://www.youtube.com/@handle).', true);
      return;
    }
    setBusy('analyze_channel');
    try {
      const res = await api.learnChannelStyle(channelUrl.trim());
      setLastLearned(res);
      const [tp, sp] = await Promise.all([api.listThumbnailPresets(), api.listSEOPresets()]);
      onThumbnailPresetsChange(tp.presets || []);
      onSeoPresetsChange(sp.presets || []);
      if (res.thumbnail_preset?.id) {
        selectThumb(res.thumbnail_preset);
      }
      if (res.seo_preset?.id) {
        selectSeo(res.seo_preset);
      }
      onNotify(
        `Analyzed "${res.profile.channel_name}" — created Thumbnail Preset (${res.thumbnail_preset.reference_images?.length || 0} ref imgs) & SEO Discovery Preset!`,
      );
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setBusy(null);
    }
  };

  const handleSaveThumb = async () => {
    if (!thumbLabel.trim() || !thumbPrompt.trim()) {
      onNotify('Preset label and prompt are required.', true);
      return;
    }
    setBusy('save_thumb');
    try {
      const res = await api.saveThumbnailPreset({
        id: thumbId || undefined,
        label: thumbLabel.trim(),
        channel_url: thumbChannelUrl.trim() || undefined,
        prompt: thumbPrompt.trim(),
        allow_people: thumbAllowPeople,
        reference_images: thumbRefs,
      });
      onThumbnailPresetsChange(res.presets);
      creatingThumbRef.current = false;
      thumbLoadedIdRef.current = res.preset.id;
      setThumbId(res.preset.id);
      setThumbRefs(res.preset.reference_images || []);
      onNotify(`Saved Thumbnail Preset "${res.preset.label}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setBusy(null);
    }
  };

  const handleDeleteThumb = async (id: string, name: string) => {
    setBusy(`del_t_${id}`);
    try {
      const res = await api.deleteThumbnailPreset(id);
      onThumbnailPresetsChange(res.presets);
      if (thumbId === id) {
        if (res.presets.length > 0) selectThumb(res.presets[0]);
        else newThumb();
      }
      onNotify(`Deleted thumbnail preset "${name}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setBusy(null);
    }
  };

  const handleUploadRefs = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    if (!thumbId) {
      onNotify('Save the preset first before uploading reference images.', true);
      return;
    }
    setBusy('upload_ref');
    try {
      let latest = thumbnailPresets;
      let saved: ThumbnailPreset | null = null;
      for (const f of Array.from(files)) {
        const res = await api.uploadPresetRefImage(thumbId, f);
        latest = res.presets;
        saved = res.preset;
      }
      onThumbnailPresetsChange(latest);
      if (saved) setThumbRefs(saved.reference_images || []);
      onNotify(`Uploaded ${files.length} reference image(s) for "${thumbLabel}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setBusy(null);
    }
  };

  const handleRemoveRef = async (url: string) => {
    if (!thumbId) return;
    setBusy(`rm_${url}`);
    try {
      const res = await api.removePresetRefImage(thumbId, url);
      onThumbnailPresetsChange(res.presets);
      setThumbRefs(res.preset.reference_images || []);
      onNotify('Removed reference image.');
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setBusy(null);
    }
  };

  const handleSaveSeo = async () => {
    if (!seoLabel.trim() || !seoPrompt.trim()) {
      onNotify('SEO preset label and skill prompt are required.', true);
      return;
    }
    setBusy('save_seo');
    try {
      const res = await api.saveSEOPreset({
        id: seoId || undefined,
        label: seoLabel.trim(),
        channel_url: seoChannelUrl.trim() || undefined,
        prompt: seoPrompt.trim(),
        title_formulas: seoTitleFormulas.trim(),
        description_rules: seoDescRules.trim(),
        tag_strategy: seoTagStrategy.trim(),
        seed_tags: seoSeedTagsCSV
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean),
        hashtags: seoHashtagsCSV
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean),
      });
      onSeoPresetsChange(res.presets);
      creatingSeoRef.current = false;
      seoLoadedIdRef.current = res.preset.id;
      setSeoId(res.preset.id);
      onNotify(`Saved SEO & Discovery Skill Preset "${res.preset.label}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setBusy(null);
    }
  };

  const handleDeleteSeo = async (id: string, name: string) => {
    setBusy(`del_s_${id}`);
    try {
      const res = await api.deleteSEOPreset(id);
      onSeoPresetsChange(res.presets);
      if (seoId === id) {
        if (res.presets.length > 0) selectSeo(res.presets[0]);
        else newSeo();
      }
      onNotify(`Deleted SEO preset "${name}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setBusy(null);
    }
  };

  const seedTagsCount = youtubeTagsCharCount(seoSeedTagsCSV);

  return (
    <div className="flex flex-col gap-3.5">
      {/* Unified YouTube Channel Analyzer -> Auto-creates BOTH Thumbnail & SEO Presets */}
      <Card>
        <div className="flex flex-col gap-3.5 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-sm font-bold">
              <Youtube size={16} />
              <span>Auto-Analyze YouTube Channel → Create Thumbnail &amp; SEO Presets</span>
            </div>
            <StepStatusPill status={ops.channel_learn} />
          </div>

          <p className="text-xs text-ink-muted" style={{ margin: 0 }}>
            Paste any reference YouTube channel URL. Studio analyzes its top-performing videos &amp; thumbnails via Gemini and automatically creates both a <strong>Thumbnail Creative Direction Preset</strong> (with visual reference thumbnails sent directly to Gemini) and an <strong>SEO &amp; Discovery Skill Prompt</strong> (for higher-CTR titles, descriptions, and Browse/Recommended tags).
          </p>

          <StepProgress status={ops.channel_learn} />

          <div className="flex flex-wrap items-center gap-2">
            <input
              type="url"
              value={channelUrl}
              onChange={(e) => setChannelUrl(e.target.value)}
              placeholder="https://www.youtube.com/@handle or /channel/UC..."
              aria-label="Reference YouTube Channel URL"
              style={{ flex: 1, minWidth: '240px' }}
            />
            <Button
              variant="primary"
              label={
                busy === 'analyze_channel' || ops.channel_learn?.state === 'running'
                  ? 'Analyzing Channel...'
                  : 'Analyze Channel & Build Presets'
              }
              icon={<Search size={14} />}
              isLoading={busy === 'analyze_channel' || ops.channel_learn?.state === 'running'}
              isDisabled={!channelUrl.trim()}
              onClick={handleAnalyzeChannel}
            />
          </div>

          {lastLearned && (
            <div className="rounded-lg border border-ok/50 bg-ok-bg px-3 py-2 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <strong>
                  Learned &ldquo;{lastLearned.profile.channel_name}&rdquo; (
                  {lastLearned.profile.top_videos?.length || 0} top videos)
                </strong>
                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    variant="secondary"
                    size="sm"
                    label="Inspect Thumbnail Preset"
                    onClick={() => {
                      setSection('thumbnail');
                      selectThumb(lastLearned.thumbnail_preset);
                    }}
                  />
                  <Button
                    variant="secondary"
                    size="sm"
                    label="Inspect SEO Skill Preset"
                    onClick={() => {
                      setSection('seo');
                      selectSeo(lastLearned.seo_preset);
                    }}
                  />
                </div>
              </div>
              {lastLearned.thumbnail_preset.reference_images &&
                lastLearned.thumbnail_preset.reference_images.length > 0 && (
                  <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', marginTop: '10px' }}>
                    {lastLearned.thumbnail_preset.reference_images.map((u) => (
                      <img
                        key={u}
                        src={u}
                        alt="Learned channel thumbnail reference"
                        style={{
                          width: '108px',
                          aspectRatio: '16/9',
                          objectFit: 'cover',
                          borderRadius: '5px',
                          border: '1px solid var(--border)',
                        }}
                      />
                    ))}
                  </div>
                )}
            </div>
          )}
        </div>
      </Card>

      {/* Switcher between Thumbnail Presets and SEO Skill Presets */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant={section === 'thumbnail' ? 'primary' : 'secondary'}
            size="sm"
            label={`Thumbnail Creative Directions (${thumbnailPresets.length})`}
            icon={<Sparkles size={13} />}
            onClick={() => setSection('thumbnail')}
          />
          <Button
            variant={section === 'seo' ? 'primary' : 'secondary'}
            size="sm"
            label={`SEO & Discovery Skill Prompts (${seoPresets.length})`}
            icon={<Tag size={13} />}
            onClick={() => setSection('seo')}
          />
        </div>

        <Button
          variant="secondary"
          size="sm"
          label={section === 'thumbnail' ? 'New Thumbnail Preset' : 'New SEO Skill Preset'}
          icon={<Plus size={13} />}
          onClick={section === 'thumbnail' ? newThumb : newSeo}
        />
      </div>

      {/* SECTION 1: THUMBNAIL CREATIVE DIRECTION PRESETS */}
      {section === 'thumbnail' && (
        <Card>
          <div className="flex flex-col gap-3.5 p-4">
            <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
              {/* Left List */}
              <div className="flex flex-col gap-3.5">
                <div className="text-xs font-semibold text-ink-muted">Saved Thumbnail Directions</div>
                {thumbnailPresets.map((p) => {
                  const active = p.id === thumbId;
                  return (
                    <div
                      key={p.id}
                      style={{
                        padding: '11px 13px',
                        borderRadius: '8px',
                        backgroundColor: 'var(--surface-2)',
                        border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border)'}`,
                        display: 'flex',
                        flexDirection: 'column',
                        gap: '7px',
                      }}
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <button
                          type="button"
                          onClick={() => selectThumb(p)}
                          style={{
                            border: 'none',
                            background: 'transparent',
                            padding: 0,
                            cursor: 'pointer',
                            textAlign: 'left',
                            color: 'var(--text)',
                            fontWeight: 700,
                            fontSize: '13.5px',
                            flex: 1,
                          }}
                        >
                          {p.label}
                        </button>
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge
                            variant="neutral"
                            label={`${p.reference_images?.length || 0} ref`}
                          />
                          {p.allow_people && <Badge variant="info" label="People OK" />}
                          <Button
                            variant={active ? 'primary' : 'secondary'}
                            size="sm"
                            label={active ? 'Editing' : 'Edit'}
                            onClick={() => selectThumb(p)}
                          />
                          <button
                            type="button"
                            aria-label={`Delete preset ${p.label}`}
                            disabled={busy === `del_t_${p.id}`}
                            onClick={() => void handleDeleteThumb(p.id, p.label)}
                            style={{
                              border: '1px solid var(--border)',
                              borderRadius: '6px',
                              background: 'var(--surface)',
                              cursor: 'pointer',
                              padding: '5px 7px',
                              color: 'var(--text-muted)',
                              display: 'inline-flex',
                              alignItems: 'center',
                            }}
                          >
                            <Trash2 size={13} />
                          </button>
                        </div>
                      </div>
                      <div style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: 1.45 }}>
                        {p.prompt}
                      </div>
                      {p.reference_images && p.reference_images.length > 0 && (
                        <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
                          {p.reference_images.map((url) => (
                            <img
                              key={url}
                              src={url}
                              alt={`${p.label} reference`}
                              style={{
                                width: '80px',
                                aspectRatio: '16/9',
                                objectFit: 'cover',
                                borderRadius: '4px',
                                border: '1px solid var(--border)',
                              }}
                            />
                          ))}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>

              {/* Right Editor */}
              <div className="rounded-lg border border-border bg-surface-2 p-3">
                <div className="flex flex-col gap-3.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <strong>{thumbId ? 'Edit Creative Direction' : 'Create Creative Direction'}</strong>
                    {thumbChannelUrl && <Badge variant="info" label="Channel-Learned" />}
                  </div>

                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">Preset Name</span>
                    <input
                      type="text"
                      value={thumbLabel}
                      onChange={(e) => setThumbLabel(e.target.value)}
                      placeholder="e.g. JAZZNE Editorial Poster"
                    />
                  </label>

                  <div className="flex flex-col gap-1">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <label htmlFor="preset-thumb-prompt" className="text-xs font-semibold text-ink-muted">
                        Dynamic AI Art-Direction Prompt (passed to Gemini + Chrome composer)
                      </label>
                      <button
                        type="button"
                        onClick={() => setThumbPrompt(buildStructuredArtPromptTemplate())}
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
                    <textarea
                      id="preset-thumb-prompt"
                      rows={11}
                      value={thumbPrompt}
                      onChange={(e) => setThumbPrompt(e.target.value)}
                      style={{
                        fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
                        fontSize: '12px',
                        lineHeight: 1.5,
                        resize: 'vertical',
                      }}
                      placeholder="[CANVAS & PHOTO TREATMENT], [TEXT LAYERS] (Text, Position, Style), and [RULES]..."
                    />
                  </div>

                  <label
                    style={{
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: '7px',
                      fontSize: '12.5px',
                      cursor: 'pointer',
                    }}
                  >
                    <input
                      type="checkbox"
                      checked={thumbAllowPeople}
                      onChange={(e) => setThumbAllowPeople(e.target.checked)}
                    />
                    <span>
                      Allow atmospheric people / silhouettes in artwork search (default: strictly no people/faces)
                    </span>
                  </label>

                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <Button
                      variant="primary"
                      label={thumbId ? 'Save Thumbnail Preset' : 'Create Thumbnail Preset'}
                      icon={<Save size={13} />}
                      isLoading={busy === 'save_thumb'}
                      onClick={handleSaveThumb}
                    />
                    {thumbId && (
                      <label
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: '6px',
                          padding: '6px 11px',
                          borderRadius: '6px',
                          border: '1px solid var(--border)',
                          backgroundColor: 'var(--surface)',
                          cursor: 'pointer',
                          fontSize: '12px',
                          fontWeight: 600,
                        }}
                      >
                        <Upload size={13} />
                        <span>{busy === 'upload_ref' ? 'Uploading...' : 'Add Reference Image(s)'}</span>
                        <input
                          type="file"
                          accept="image/*"
                          multiple
                          style={{ display: 'none' }}
                          onChange={(e) => void handleUploadRefs(e.target.files)}
                        />
                      </label>
                    )}
                  </div>

                  <div className="flex flex-col gap-3.5">
                    <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '12px', fontWeight: 600, color: 'var(--text-muted)' }}>
                      <ImageIcon size={13} />
                      <span>Visual Reference Images Sent to Gemini ({thumbRefs.length})</span>
                    </div>
                    {thumbRefs.length === 0 ? (
                      <div className="text-xs text-ink-muted">
                        {thumbId
                          ? 'No reference images attached yet. Upload examples or analyze a channel above.'
                          : 'Save this preset first to attach visual reference images.'}
                      </div>
                    ) : (
                      <div className="grid grid-cols-[repeat(auto-fill,minmax(160px,1fr))] gap-2.5">
                        {thumbRefs.map((url) => (
                          <div
                            key={url}
                            style={{
                              border: '1px solid var(--border)',
                              borderRadius: '6px',
                              backgroundColor: 'var(--surface)',
                              padding: '6px',
                              display: 'flex',
                              flexDirection: 'column',
                              gap: '6px',
                            }}
                          >
                            <img
                              src={url}
                              alt={`${thumbLabel} reference`}
                              style={{
                                width: '100%',
                                aspectRatio: '16/9',
                                objectFit: 'cover',
                                borderRadius: '4px',
                              }}
                            />
                            <Button
                              variant="ghost"
                              size="sm"
                              label="Remove"
                              icon={<Trash2 size={12} />}
                              isLoading={busy === `rm_${url}`}
                              onClick={() => void handleRemoveRef(url)}
                            />
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                </div>
              </div>
            </div>
          </div>
        </Card>
      )}

      {/* SECTION 2: SEO & DISCOVERY SKILL PROMPT PRESETS */}
      {section === 'seo' && (
        <Card>
          <div className="flex flex-col gap-3.5 p-4">
            <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
              {/* Left List */}
              <div className="flex flex-col gap-3.5">
                <div className="text-xs font-semibold text-ink-muted">
                  Saved SEO &amp; Recommendation Skill Prompts
                </div>
                {seoPresets.map((p) => {
                  const active = p.id === seoId;
                  return (
                    <div
                      key={p.id}
                      style={{
                        padding: '11px 13px',
                        borderRadius: '8px',
                        backgroundColor: 'var(--surface-2)',
                        border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border)'}`,
                        display: 'flex',
                        flexDirection: 'column',
                        gap: '6px',
                      }}
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <button
                          type="button"
                          onClick={() => selectSeo(p)}
                          style={{
                            border: 'none',
                            background: 'transparent',
                            padding: 0,
                            cursor: 'pointer',
                            textAlign: 'left',
                            color: 'var(--text)',
                            fontWeight: 700,
                            fontSize: '13.5px',
                            flex: 1,
                          }}
                        >
                          {p.label}
                        </button>
                        <div className="flex flex-wrap items-center gap-2">
                          {p.seed_tags && p.seed_tags.length > 0 && (
                            <Badge variant="neutral" label={`${p.seed_tags.length} seed tags`} />
                          )}
                          <Button
                            variant={active ? 'primary' : 'secondary'}
                            size="sm"
                            label={active ? 'Editing' : 'Edit'}
                            onClick={() => selectSeo(p)}
                          />
                          <button
                            type="button"
                            aria-label={`Delete SEO preset ${p.label}`}
                            disabled={busy === `del_s_${p.id}`}
                            onClick={() => void handleDeleteSeo(p.id, p.label)}
                            style={{
                              border: '1px solid var(--border)',
                              borderRadius: '6px',
                              background: 'var(--surface)',
                              cursor: 'pointer',
                              padding: '5px 7px',
                              color: 'var(--text-muted)',
                              display: 'inline-flex',
                              alignItems: 'center',
                            }}
                          >
                            <Trash2 size={13} />
                          </button>
                        </div>
                      </div>
                      <div style={{ fontSize: '12px', color: 'var(--text-muted)', lineHeight: 1.45 }}>
                        {p.prompt}
                      </div>
                    </div>
                  );
                })}
              </div>

              {/* Right Editor */}
              <div className="rounded-lg border border-border bg-surface-2 p-3">
                <div className="flex flex-col gap-3.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <strong>{seoId ? 'Edit SEO Skill Prompt' : 'Create SEO Skill Prompt'}</strong>
                    {seoChannelUrl && <Badge variant="info" label="Channel-Learned" />}
                  </div>

                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">Skill Preset Name</span>
                    <input
                      type="text"
                      value={seoLabel}
                      onChange={(e) => setSeoLabel(e.target.value)}
                      placeholder="e.g. High-CTR Late Night Focus Mix"
                    />
                  </label>

                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">
                      Core Copywriting &amp; Discovery Skill Prompt
                    </span>
                    <textarea
                      rows={4}
                      value={seoPrompt}
                      onChange={(e) => setSeoPrompt(e.target.value)}
                      placeholder="Instructions for maximizing CTR on Homepage Browse and Up-Next Suggested Videos..."
                    />
                  </label>

                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">CTR Title Formulas</span>
                    <textarea
                      rows={2}
                      value={seoTitleFormulas}
                      onChange={(e) => setSeoTitleFormulas(e.target.value)}
                      placeholder="[Mood Scene] — [Genre] for [Activity]"
                    />
                  </label>

                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">Description Craft Rules</span>
                    <textarea
                      rows={2}
                      value={seoDescRules}
                      onChange={(e) => setSeoDescRules(e.target.value)}
                    />
                  </label>

                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">
                      Browse &amp; Recommended Tag Strategy
                    </span>
                    <textarea
                      rows={2}
                      value={seoTagStrategy}
                      onChange={(e) => setSeoTagStrategy(e.target.value)}
                    />
                  </label>

                  <div className="flex flex-col gap-1">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="text-xs font-semibold text-ink-muted">Seed Tags (comma-separated)</span>
                      <Badge
                        variant={
                          seedTagsCount > YT_TAGS_MAX
                            ? 'error'
                            : seedTagsCount > 450
                              ? 'warning'
                              : 'neutral'
                        }
                        label={`${seedTagsCount} / ${YT_TAGS_MAX} YT chars`}
                      />
                    </div>
                    <input
                      type="text"
                      value={seoSeedTagsCSV}
                      aria-invalid={seedTagsCount > YT_TAGS_MAX}
                      onChange={(e) => setSeoSeedTagsCSV(e.target.value)}
                      placeholder="instrumental jazz, focus music, late night study..."
                    />
                  </div>

                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">Default Hashtags (max 3)</span>
                    <input
                      type="text"
                      value={seoHashtagsCSV}
                      onChange={(e) => setSeoHashtagsCSV(e.target.value)}
                      placeholder="#InstrumentalMix, #FocusMusic, #LateNightVibes"
                    />
                  </label>

                  <div>
                    <Button
                      variant="primary"
                      label={seoId ? 'Save SEO Skill Preset' : 'Create SEO Skill Preset'}
                      icon={<Save size={13} />}
                      isLoading={busy === 'save_seo'}
                      onClick={handleSaveSeo}
                    />
                  </div>
                </div>
              </div>
            </div>
          </div>
        </Card>
      )}
    </div>
  );
});
