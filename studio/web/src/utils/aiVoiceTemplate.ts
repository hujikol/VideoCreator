import type { ABCCompositionResult, SynthJobState, SynthSoundEntry } from '../types';

export function buildExternalAITemplate({
  sounds,
  comp,
  job,
  abc,
  preset,
}: {
  sounds: SynthSoundEntry[];
  comp?: ABCCompositionResult | null;
  job?: SynthJobState | null;
  abc?: string;
  preset?: string;
}): string {
  const sfz = sounds.filter((s) => s.engine === 'sfizz');
  const sfzByCat = new Map<string, SynthSoundEntry[]>();
  for (const s of sfz) {
    const list = sfzByCat.get(s.category) || [];
    list.push(s);
    sfzByCat.set(s.category, list);
  }

  const sfzLines: string[] = [];
  for (const [cat, list] of Array.from(sfzByCat.entries()).sort((a, b) => a[0].localeCompare(b[0]))) {
    sfzLines.push(`- **${cat}:** ${list.slice(0, 14).map((s) => s.name).join(', ')}`);
  }

  const gmQuickRef = [
    '0 Acoustic Grand Piano',
    '4 Electric Piano 1 (Rhodes)',
    '11 Vibraphone',
    '24 Nylon Guitar',
    '26 Jazz Electric Guitar',
    '32 Acoustic Upright Bass',
    '33 Fingered Electric Bass',
    '40 Violin',
    '42 Cello',
    '48 String Ensemble',
    '56 Trumpet',
    '65 Alto Sax',
    '66 Tenor Sax',
    '73 Flute',
    '89 Warm Pad',
  ];

  const activeVoices =
    job?.tracks?.length
      ? job.tracks
          .map(
            (t) =>
              `- V:${t.track_id + 1} "${t.name}" (GM ${t.original_program}${t.is_drum ? ' / Drums' : ''}, sound: ${t.sound_id})`,
          )
          .join('\n')
      : '(none rendered yet)';

  const metaLines = [
    `Title: ${job?.title || comp?.title || 'Untitled'}`,
    `BPM: ${comp?.detected_bpm || 'auto'}`,
    `Key: ${comp?.detected_key || 'auto'}`,
    `Meter: ${comp?.meter || '4/4'}`,
    `Mastering Preset: ${preset || job?.mastering?.preset || 'jazz_club'}`,
    comp?.chord_summary ? `Chords: ${comp.chord_summary}` : '',
    comp?.mood_summary ? `Mood: ${comp.mood_summary}` : '',
  ]
    .filter(Boolean)
    .join('\n');

  const trimmedABC = (abc || '').trim();

  return [
    '# VideoCreator Local ABC 2.1 Synth — External AI Voice & Score Template',
    '',
    'Return ONLY valid **ABC 2.1** notation (no prose or markdown fences if pasting straight back into our editor).',
    '',
    '## 1. Installed Hero SFZ Instruments (auto-matched by voice name / GM program)',
    sfzLines.length > 0 ? sfzLines.join('\n') : '- (Start Local Synth to populate full SFZ bank list)',
    '',
    '## 2. Common FluidSynth GM Programs (`%%MIDI program N`)',
    gmQuickRef.map((x) => `- ${x}`).join('\n'),
    '',
    '## 3. ABC 2.1 Rules Required by Our Local Renderer (`abc2midi` + `sfizz_render` + `midi_humanizer`)',
    '- Required header order: `X:1`, `T:<Title>`, `M:4/4`, `L:1/8`, `Q:1/4=<BPM>`, `K:<Key>`',
    '- Declare every voice before body using `[V:id name="..." clef=treble|bass|perc]` and `%%MIDI program <0-127>` (use `%%MIDI channel 10` for drums).',
    '- Keep every bar rhythmically exact to `M:` (e.g. 8 eighth-notes per 4/4 bar). Avoid unclosed ties/slurs or broken tuplets.',
    '- Use dynamics for human phrasing: `!pp!`, `!p!`, `!mp!`, `!mf!`, `!f!`, `!<(! ... !<)!`.',
    '- Drum ghost-note pitch map on `K:C clef=perc` (channel 10): `c` = soft feathered kick, `d` = soft ghost snare, `f` = soft closed hat, `g` = soft ride tap.',
    '- Keep melodic phrasing intact when asked to preserve the melody; vary voicings, counterpoint, rhythm, and dynamics in backing voices.',
    '',
    '## 4. Current Track Context',
    metaLines,
    '',
    'Active Voices:',
    activeVoices,
    ...(trimmedABC ? ['', '## 5. Current ABC 2.1 Score', trimmedABC] : []),
  ].join('\n');
}
