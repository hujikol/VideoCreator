package reference

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// GenreDNA holds musical defaults for a genre family or specific genre hint.
type GenreDNA struct {
	Family      string   `json:"family"`
	BPMRange    [2]int   `json:"bpm_range"`
	DefaultBPM  int      `json:"default_bpm"`
	Timesig     string   `json:"timesig"`
	Key         string   `json:"key"`
	Instruments []string `json:"instruments"`
	Moods       []string `json:"moods"`
	Texture     string   `json:"texture"`
	Vocal       string   `json:"vocal"`
	Rhythm      string   `json:"rhythm"`
}

// GenreListResult mirrors the API response returned by GET /api/reference/genres.
type GenreListResult struct {
	Categories    []string       `json:"categories"`
	Genres        []string       `json:"genres"`
	TotalUnique   int            `json:"total_unique"`
	DNA           *GenreDNA      `json:"dna,omitempty"`
	SampleCaption string         `json:"sample_caption,omitempty"`
	SampleMeta    map[string]any `json:"sample_meta,omitempty"`
}

type genreCat struct {
	Name   string
	Family string
	Genres []string
}

type genreHint struct {
	Key         string
	BPM         int
	Instruments []string
	Rhythm      string
}

var familyDNA = map[string]GenreDNA{
	"Classical":     {Family: "Classical", BPMRange: [2]int{60, 128}, DefaultBPM: 88, Timesig: "4", Key: "C Major", Instruments: splitPipe("grand piano|orchestral strings|violin|cello|woodwinds|french horn"), Moods: splitPipe("majestic|expressive|cinematic"), Texture: "concert hall acoustics", Vocal: "operatic soprano or choir", Rhythm: "expressive classical phrasing"},
	"Blues_Jazz":    {Family: "Blues_Jazz", BPMRange: [2]int{70, 165}, DefaultBPM: 108, Timesig: "4", Key: "Bb Major", Instruments: splitPipe("saxophone|electric guitar|acoustic piano|upright bass|brushed drums|hammond organ"), Moods: splitPipe("soulful|smooth|smoky"), Texture: "vintage club acoustics", Vocal: "velvety soulful vocal", Rhythm: "swung groove and walking bass"},
	"Country_Folk":  {Family: "Country_Folk", BPMRange: [2]int{74, 135}, DefaultBPM: 102, Timesig: "4", Key: "G Major", Instruments: splitPipe("acoustic guitar|fiddle|banjo|pedal steel|mandolin|upright bass"), Moods: splitPipe("heartfelt|earthy|nostalgic"), Texture: "warm organic acoustics", Vocal: "warm storytelling vocal", Rhythm: "steady acoustic folk strum"},
	"RnB_Soul":      {Family: "RnB_Soul", BPMRange: [2]int{72, 122}, DefaultBPM: 98, Timesig: "4", Key: "F Minor", Instruments: splitPipe("rhodes piano|slap bass|funk guitar|brass horns|tight pocket drums"), Moods: splitPipe("groovy|sensual|smooth"), Texture: "silky studio pocket polish", Vocal: "silky falsetto and R&B harmonies", Rhythm: "syncopated pocket groove"},
	"Pop":           {Family: "Pop", BPMRange: [2]int{95, 132}, DefaultBPM: 118, Timesig: "4", Key: "C Major", Instruments: splitPipe("shimmering synths|electronic drums|electric bass|clean guitar|bright piano"), Moods: splitPipe("catchy|euphoric|radiant"), Texture: "radio-ready wide stereo mix", Vocal: "clear emotive pop lead", Rhythm: "driving 4/4 pop bounce"},
	"Rock_Punk":     {Family: "Rock_Punk", BPMRange: [2]int{95, 175}, DefaultBPM: 128, Timesig: "4", Key: "E Minor", Instruments: splitPipe("overdriven electric guitars|live drum kit|driving bass|analog synth"), Moods: splitPipe("anthemic|energetic|rebellious"), Texture: "thick studio rock wall", Vocal: "passionate rock vocal", Rhythm: "driving rock backbeat"},
	"Metal_Ind":     {Family: "Metal_Ind", BPMRange: [2]int{100, 205}, DefaultBPM: 146, Timesig: "4", Key: "D Minor", Instruments: splitPipe("high-gain distorted guitars|double-kick drums|aggressive bass|industrial synths"), Moods: splitPipe("aggressive|dark|epic"), Texture: "crushing modern heavy mix", Vocal: "soaring metal or harsh vocals", Rhythm: "chugging riffs and heavy pulse"},
	"HipHop":        {Family: "HipHop", BPMRange: [2]int{70, 150}, DefaultBPM: 92, Timesig: "4", Key: "C Minor", Instruments: splitPipe("deep 808 sub bass|boom-bap drums|hi-hat rolls|chopped soul sample|dark piano"), Moods: splitPipe("confident|gritty|hypnotic"), Texture: "hard-hitting sub bass mix", Vocal: "rhythmic rap flow or melodic trap", Rhythm: "head-nodding syncopated groove"},
	"Reggae":        {Family: "Reggae", BPMRange: [2]int{72, 138}, DefaultBPM: 86, Timesig: "4", Key: "G Minor", Instruments: splitPipe("offbeat skank guitar|dub sub bass|one-drop drums|hammond organ|brass horns"), Moods: splitPipe("laid-back|sun-drenched|hypnotic"), Texture: "dub tape delay and spring reverb", Vocal: "smooth roots reggae vocal", Rhythm: "one-drop beat with offbeat skank"},
	"House_Disco":   {Family: "House_Disco", BPMRange: [2]int{118, 132}, DefaultBPM: 124, Timesig: "4", Key: "A Minor", Instruments: splitPipe("punchy 909 kick|offbeat hi-hats|house bassline|rhodes chords|piano stabs"), Moods: splitPipe("euphoric|hypnotic|groovy"), Texture: "sidechained club pump", Vocal: "soulful house vocal or chops", Rhythm: "four-on-the-floor house groove"},
	"Techno_Trance": {Family: "Techno_Trance", BPMRange: [2]int{126, 155}, DefaultBPM: 138, Timesig: "4", Key: "F Minor", Instruments: splitPipe("pounding kick|acid 303|supersaw lead|modular arpeggios|lush pads"), Moods: splitPipe("hypnotic|euphoric|relentless"), Texture: "vast warehouse/festival reverb", Vocal: "ethereal vocal or vocoder", Rhythm: "relentless driving 4/4 pulse"},
	"DnB_Break":     {Family: "DnB_Break", BPMRange: [2]int{130, 178}, DefaultBPM: 166, Timesig: "4", Key: "F Minor", Instruments: splitPipe("chopped amen breakbeat|reese bass|sub bass|wobble synth|liquid pads"), Moods: splitPipe("adrenaline-fueled|futuristic|skippy"), Texture: "razor-sharp transients and heavy sub", Vocal: "soulful liquid vocal or UK MC", Rhythm: "fast syncopated breakbeat"},
	"Ambient_Synth": {Family: "Ambient_Synth", BPMRange: [2]int{65, 118}, DefaultBPM: 96, Timesig: "4", Key: "A Minor", Instruments: splitPipe("analog synth pads|retro Juno arpeggios|gated reverb drums|electric piano|8-bit lead"), Moods: splitPipe("dreamy|nostalgic|atmospheric"), Texture: "warm VHS glow and space reverb", Vocal: "soft dreamy reverb vocal", Rhythm: "hypnotic chillout groove"},
	"Latin":         {Family: "Latin", BPMRange: [2]int{88, 136}, DefaultBPM: 105, Timesig: "4", Key: "A Minor", Instruments: splitPipe("nylon-string guitar|congas and bongos|timbales|trumpets|montuno piano|tumbao bass"), Moods: splitPipe("passionate|festive|vibrant"), Texture: "warm live percussion and brass", Vocal: "passionate Latin vocal with coro", Rhythm: "clave-anchored Latin syncopation"},
	"African":       {Family: "African", BPMRange: [2]int{96, 128}, DefaultBPM: 112, Timesig: "4", Key: "G Major", Instruments: splitPipe("log drum bass|talking drum|kora|clean guitars|afrobeat horns|shekere"), Moods: splitPipe("infectious|joyful|vibrant"), Texture: "warm organic percussion clarity", Vocal: "Afro-fusion call-and-response", Rhythm: "polyrhythmic Afro groove"},
	"Asian":         {Family: "Asian", BPMRange: [2]int{82, 136}, DefaultBPM: 110, Timesig: "4", Key: "D Minor", Instruments: splitPipe("gamelan metallophones|kendang drum|guzheng|erhu|koto|sitar|tabla|suling flute"), Moods: splitPipe("ornate|emotive|mystical"), Texture: "shimmering pentatonic clarity", Vocal: "emotive ornate or Asian pop vocal", Rhythm: "intricate interlocking percussion"},
	"World_ME_EU":   {Family: "World_ME_EU", BPMRange: [2]int{84, 142}, DefaultBPM: 110, Timesig: "4", Key: "D Minor", Instruments: splitPipe("oud|accordion|balkan brass|flamenco guitar|darbuka drum|celtic fiddle|bouzouki"), Moods: splitPipe("passionate|mystical|festive"), Texture: "lively modal acoustic warmth", Vocal: "expressive regional folk vocal", Rhythm: "traditional dance percussion"},
	"Stage_Gospel":  {Family: "Stage_Gospel", BPMRange: [2]int{72, 136}, DefaultBPM: 100, Timesig: "4", Key: "Eb Major", Instruments: splitPipe("epic brass|orchestral strings|hammond B3|gospel choir|grand piano|taiko drums"), Moods: splitPipe("cinematic|uplifting|heroic"), Texture: "widescreen hall acoustics", Vocal: "powerful choir or theatrical vocal", Rhythm: "dramatic builds and backbeat"},
}

var genreHints = []genreHint{
	{Key: "dangdut", BPM: 118, Instruments: splitPipe("kendang drum|tabla|suling bamboo flute|electric guitar|synth|mandolin"), Rhythm: "syncopated Indonesian dangdut kendang groove"},
	{Key: "gamelan", BPM: 96, Instruments: splitPipe("bronze metallophones|hanging gongs|bonang|kendang drums|suling flute"), Rhythm: "interlocking Javanese/Balinese kotekan polyrhythm"},
	{Key: "keroncong", BPM: 88, Instruments: splitPipe("cak and cuk ukuleles|cello pizzicato bass|flute|violin|acoustic guitar"), Rhythm: "lilting interlocking keroncong strum"},
	{Key: "bossa nova", BPM: 124, Instruments: splitPipe("nylon-string guitar|brushed snare|upright bass|warm flute"), Rhythm: "syncopated Brazilian bossa nova clave"},
	{Key: "reggaeton", BPM: 94, Instruments: splitPipe("punchy dembow drums|808 sub bass|Latin synth plucks|nylon guitar"), Rhythm: "hypnotic Latin dembow rhythm"},
	{Key: "amapiano", BPM: 113, Instruments: splitPipe("percussive log drum bass|shakers|jazzy Rhodes chords|atmospheric pads"), Rhythm: "South African amapiano log-drum bounce"},
	{Key: "city pop", BPM: 116, Instruments: splitPipe("slap bass|DX7 electric piano|brass synth stabs|funky guitar|80s drums"), Rhythm: "breezy 1980s Tokyo funk-boogie groove"},
	{Key: "k-pop", BPM: 124, Instruments: splitPipe("glossy synths|808 and trap hats|funky bass|vocal chops"), Rhythm: "tight high-energy choreographed beat"},
	{Key: "lofi hip-hop", BPM: 78, Instruments: splitPipe("dusty Rhodes piano|warm jazz guitar|vinyl crackle|soft boom-bap drums"), Rhythm: "relaxed swung lo-fi study beat"},
	{Key: "uk drill", BPM: 142, Instruments: splitPipe("sliding 808 glides|haunting piano and strings|syncopated snare|hi-hat triplets"), Rhythm: "menacing sliding-808 drill cadence"},
	{Key: "phonk", BPM: 132, Instruments: splitPipe("distorted 808 cowbell|clipped 808 bass|chopped Memphis vocals|trap hats"), Rhythm: "aggressive distorted phonk stomp"},
	{Key: "shoegaze", BPM: 112, Instruments: splitPipe("fuzz and reverse-reverb guitars|dreamy bass|washed-out drums|ethereal pads"), Rhythm: "swirling wall-of-sound pulse"},
	{Key: "synthwave", BPM: 110, Instruments: splitPipe("analog Juno arpeggios|fat Moog bass|gated reverb snare|nostalgic lead synth"), Rhythm: "driving 1980s neon pulse"},
}

var musicmapCategories = []genreCat{
	{Name: "Classical, Folk & Utility", Family: "Classical", Genres: splitPipe("Medieval Classical|Renaissance Classical|Baroque Classical|Classical Period|Romantic Classical|Modern Classical|Contemporary Classical|Symphony|Chamber Music|Opera|Solo Instrumental|Choral Classical|Film & TV Soundtrack|Video Game Soundtrack|Celtic Folk|Nordic Folk|African Folk|Asian Folk|European Folk|North American Folk|Appalachian Folk|Latin Folk")},
	{Name: "Cuban, Latin & World", Family: "Latin", Genres: splitPipe("Son Cubano|Danzón|Bolero|Rumba|Mambo & Cha-Cha-Cha|Salsa|Timba|Baile-Funk|Merengue|Boogaloo|Bossa Nova|Calypso|Cumbia|Milonga|Samba|Tango|Tropicália|Zouk|Balkan Beat|Bhangra|Indian Raga|Highlife|Afrobeat|Worldbeat|Arabian Pop|Pop Raï")},
	{Name: "Gospel", Family: "Stage_Gospel", Genres: splitPipe("Spirituals & Worksongs|Traditional Gospel|Modern Gospel|Christian Contemporary (CCM)")},
	{Name: "Blues", Family: "Blues_Jazz", Genres: splitPipe("Ragtime & Stride|Country & Folk Blues|Boogie Woogie|Jump Blues|Chicago Blues|Electric Texas Blues|West Coast Blues|Swamp Blues|Soul Blues|Blues Rock")},
	{Name: "Jazz", Family: "Blues_Jazz", Genres: splitPipe("New Orleans & Dixieland|Chicago Jazz|Swing & Big Band|Bebop|Cool Jazz|Hard Bop|Modal Jazz & Third Stream|Soul Jazz & Jazz-Funk|Free Jazz|Jazz Fusion|Smooth Jazz|Acid Jazz|Nu Jazz|Nordic Jazz|Electro Swing")},
	{Name: "Country", Family: "Country_Folk", Genres: splitPipe("Classic Country|Western Swing|Bluegrass|Honky Tonk|Nashville Sound|Outlaw Country|Country Pop & Rock|Americana & Alt-Country")},
	{Name: "R&B, Soul & Funk", Family: "RnB_Soul", Genres: splitPipe("Classic R&B|Doo-Wop|Detroit Soul (Motown)|Memphis & Southern Soul|Philly Soul|Early Funk & P-Funk|Disco|Go-Go|Boogie & Electrofunk|New Jack Swing|Contemporary R&B|Neo-Soul|Deep Funk|Nu-Disco & Funktronica")},
	{Name: "Rock 'n' Roll & Classic Rock", Family: "Rock_Punk", Genres: splitPipe("Rockabilly & Rock 'n' Roll|Surf Rock|Garage Rock|Folk Rock|Psychedelic & Acid Rock|Southern Rock|Heartland Rock|Hard Rock|Progressive & Symphonic Rock|Glam Rock")},
	{Name: "Punk, Wave & Hardcore", Family: "Rock_Punk", Genres: splitPipe("Punk Rock|Post-Punk|New Wave|Synthpop & New Romantics|No Wave|Hardcore Punk|Post-Hardcore|Metalcore|Math Rock")},
	{Name: "Alternative & Indie Rock", Family: "Rock_Punk", Genres: splitPipe("Jangle Pop & Indie Rock|Dream Pop & Shoegaze|Noise Rock|Alternative Rock|Grunge|Post-Rock|Indietronica & Chillwave|Dance-Punk|Indie Folk")},
	{Name: "Pop", Family: "Pop", Genres: splitPipe("Singer-Songwriter|Soft Rock|Pop Rock|Disco Pop|Hi-NRG & Eurodisco|Electropop|Dance Pop|Britpop|Indie Pop|City Pop|J-Pop|K-Pop|C-Pop|Indo Pop|Hyperpop")},
	{Name: "Heavy Metal & Industrial", Family: "Metal_Ind", Genres: splitPipe("Classic Heavy Metal|Thrash Metal|Doom Metal|Power Metal|Death Metal|Black Metal|Progressive Metal|Symphonic Metal|Nu Metal|Krautrock|Gothic Rock|Darkwave & Coldwave|EBM|Dark Ambient")},
	{Name: "Jamaican & Reggae", Family: "Reggae", Genres: splitPipe("Mento|Ska|Rocksteady|Roots Reggae|Dub|Lovers Rock|Ragga|Dancehall|Reggaeton")},
	{Name: "Rap & Hip-Hop", Family: "HipHop", Genres: splitPipe("Old Skool Rap|Golden Age Hip-Hop|Boom Bap|Lofi Hip-Hop|Jazz Rap|West Coast G-Funk|East Coast Hip-Hop|Trap|UK Drill|Drift Phonk|Glitch Hop")},
	{Name: "Breakbeat & Drum 'n' Bass", Family: "DnB_Break", Genres: splitPipe("Electro|Trip Hop|Big Beat|UK Garage (2-Step)|Broken Beat|Grime|Jungle & DnB|Liquid Funk|Neurofunk|Dubstep|Post-Dubstep|Future Bass & Future Garage")},
	{Name: "House, Techno & Trance", Family: "House_Disco", Genres: splitPipe("Chicago House|Deep House|Progressive House|French House|Microhouse|Tech House|Afro House|Amapiano|Detroit Techno|Ambient Techno & IDM|Minimal Techno|Hardstyle|Psytrance|Dream Trance|Progressive Trance")},
	{Name: "Downtempo & Ambient", Family: "Ambient_Synth", Genres: splitPipe("Minimalism|Lounge|New Age|Ambient Electronica|Ambient House & Chill-Out|Chiptune|Glitch|Synthwave|Vaporwave")},
	{Name: "Asian & Regional", Family: "Asian", Genres: splitPipe("Gamelan|Dangdut|Keroncong|Indian Classical|Flamenco|Film Score")},
}

type famRule struct {
	re  *regexp.Regexp
	fam string
}

var famRules = []famRule{
	{regexp.MustCompile(`(?i)gamelan|dangdut|keroncong|asian|j-pop|k-pop|c-pop|enka|bhangra|raga|carnatic|hindustani|filmi|indo pop|chinese|japanese|korean|indian|indonesian`), "Asian"},
	{regexp.MustCompile(`(?i)arab|middle east|turkish|persian|oud|balkan|flamenco|fado|celtic|chanson|european|nordic`), "World_ME_EU"},
	{regexp.MustCompile(`(?i)african|afro|amapiano|highlife|soukous|kwaito`), "African"},
	{regexp.MustCompile(`(?i)latin|caribbean|salsa|samba|bossa|cumbia|reggaeton|tango|bachata|merengue|calypso|soca|brazilian|cuban|bolero`), "Latin"},
	{regexp.MustCompile(`(?i)reggae|ska|dub|dancehall|rocksteady|jamaican`), "Reggae"},
	{regexp.MustCompile(`(?i)hip-hop|hip hop|rap|trap|drill|phonk|boom bap|grime|g-funk|lofi`), "HipHop"},
	{regexp.MustCompile(`(?i)drum and bass|dnb|jungle|dubstep|neurofunk|liquid funk|future bass|breakbeat|garage|2-step|big beat|trip hop`), "DnB_Break"},
	{regexp.MustCompile(`(?i)techno|trance|psytrance|hardstyle|rave`), "Techno_Trance"},
	{regexp.MustCompile(`(?i)house|disco|eurodance|moombahton|italo`), "House_Disco"},
	{regexp.MustCompile(`(?i)ambient|synthwave|vaporwave|downtempo|chill|new age|chiptune|glitch|lo-fi|lounge`), "Ambient_Synth"},
	{regexp.MustCompile(`(?i)metal|djent|thrash|deathcore|metalcore|doom|industrial|goth|darkwave|ebm`), "Metal_Ind"},
	{regexp.MustCompile(`(?i)rock|punk|emo|grunge|shoegaze|britpop|indie|new wave|post-punk|synthpop`), "Rock_Punk"},
	{regexp.MustCompile(`(?i)r&b|soul|funk|motown|doo-wop|boogie`), "RnB_Soul"},
	{regexp.MustCompile(`(?i)jazz|blues|bebop|swing|big band|ragtime`), "Blues_Jazz"},
	{regexp.MustCompile(`(?i)country|folk|bluegrass|americana|honky tonk`), "Country_Folk"},
	{regexp.MustCompile(`(?i)gospel|soundtrack|film|theatre|score`), "Stage_Gospel"},
	{regexp.MustCompile(`(?i)classical|baroque|opera|symphony|chamber|renaissance|medieval|romantic`), "Classical"},
}

var (
	genreToFamily map[string]string
	allGenres     []string
)

func init() {
	genreToFamily = make(map[string]string, 256)
	seen := make(map[string]bool, 256)
	for _, c := range musicmapCategories {
		for _, g := range c.Genres {
			if !seen[g] {
				seen[g] = true
				allGenres = append(allGenres, g)
				genreToFamily[g] = c.Family
			}
		}
	}
	sort.Slice(allGenres, func(i, j int) bool {
		return strings.ToLower(allGenres[i]) < strings.ToLower(allGenres[j])
	})
}

func splitPipe(s string) []string {
	parts := strings.Split(s, "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func classifyFamily(cat, genre string) string {
	text := cat + " " + genre
	for _, r := range famRules {
		if r.re.MatchString(text) {
			return r.fam
		}
	}
	return "Pop"
}

// GetGenreDNA returns musical BPM, key, core instruments, moods, and mix texture for a genre.
func GetGenreDNA(genre string) GenreDNA {
	fam, ok := genreToFamily[genre]
	if !ok {
		fam = classifyFamily("", genre)
	}
	base, ok := familyDNA[fam]
	if !ok {
		base = familyDNA["Pop"]
	}
	out := base
	out.Instruments = append([]string(nil), base.Instruments...)
	out.Moods = append([]string(nil), base.Moods...)

	low := strings.ToLower(strings.TrimSpace(genre))
	for _, h := range genreHints {
		if h.Key == low || (len(h.Key) >= 5 && strings.Contains(low, h.Key)) {
			out.DefaultBPM = h.BPM
			out.Instruments = append([]string(nil), h.Instruments...)
			out.Rhythm = h.Rhythm
			break
		}
	}
	return out
}

// BuildGenrePrompt formats a clean, anti-clutter ACE-Step 1.5 caption from 1 or 2 genres.
func BuildGenrePrompt(primary, fuseWith string, instrumental bool) (string, map[string]any) {
	g1 := strings.TrimSpace(primary)
	if g1 == "" {
		g1 = "Pop"
	}
	g2 := strings.TrimSpace(fuseWith)
	fuse := g2 != "" && !strings.EqualFold(g2, "none") && !strings.EqualFold(g2, g1)

	d1 := GetGenreDNA(g1)
	var d2 *GenreDNA
	if fuse {
		v := GetGenreDNA(g2)
		d2 = &v
	}

	genrePhrase := g1
	if fuse {
		genrePhrase = fmt.Sprintf("%s fused with %s", g1, g2)
	}

	// Cap core instruments at 4 to keep ACE-Step arrangements clean and uncluttered.
	insts := make([]string, 0, 4)
	seenInst := map[string]bool{}
	addInst := func(list []string, limit int) {
		for _, item := range list {
			if len(insts) >= limit {
				return
			}
			k := strings.ToLower(item)
			if !seenInst[k] {
				seenInst[k] = true
				insts = append(insts, item)
			}
		}
	}
	if d2 != nil {
		addInst(d1.Instruments, 2)
		addInst(d2.Instruments, 4)
	} else {
		addInst(d1.Instruments, 4)
	}

	lead := genrePhrase
	if instrumental {
		lead = "Instrumental " + genrePhrase
	}
	moods := d1.Moods
	if len(moods) > 2 {
		moods = moods[:2]
	}

	parts := []string{
		lead,
		strings.Join(moods, ", ") + " atmosphere",
		"featuring " + strings.Join(insts, ", "),
		d1.Rhythm,
		d1.Texture,
	}
	if instrumental {
		parts = append(parts, "purely instrumental, no vocals")
	} else {
		parts = append(parts, "with "+d1.Vocal)
	}
	cap := TruncatePrompt(strings.Join(parts, ", "), 340)

	bpm := d1.DefaultBPM
	if d2 != nil {
		bpm = int(math.Round(float64(d1.DefaultBPM+d2.DefaultBPM) / 2.0))
	}
	meta := map[string]any{
		"family":        d1.Family,
		"bpm":           bpm,
		"bpm_range":     d1.BPMRange,
		"keyscale":      d1.Key,
		"timesignature": d1.Timesig,
	}
	return cap, meta
}

// QueryGenres searches the local pure-Go genre catalog without calling Colab or Python.
func QueryGenres(cat, query, dnaFor, fuseWith string, instrumental bool) *GenreListResult {
	cats := make([]string, 0, len(musicmapCategories))
	var pool []string
	catTrim := strings.TrimSpace(cat)
	if catTrim == "" || strings.EqualFold(catTrim, "All Categories") {
		pool = append([]string(nil), allGenres...)
	}
	for _, c := range musicmapCategories {
		cats = append(cats, c.Name)
		if catTrim != "" && strings.EqualFold(c.Name, catTrim) {
			pool = append([]string(nil), c.Genres...)
		}
	}
	if len(pool) == 0 {
		pool = append([]string(nil), allGenres...)
	}

	ql := strings.ToLower(strings.TrimSpace(query))
	filtered := make([]string, 0, len(pool))
	for _, g := range pool {
		if ql == "" || strings.Contains(strings.ToLower(g), ql) || strings.Contains(strings.ToLower(genreToFamily[g]), ql) {
			filtered = append(filtered, g)
		}
	}
	if len(filtered) > 300 {
		filtered = filtered[:300]
	}

	res := &GenreListResult{
		Categories:  cats,
		Genres:      filtered,
		TotalUnique: len(allGenres),
	}
	if strings.TrimSpace(dnaFor) != "" {
		dna := GetGenreDNA(dnaFor)
		cap, meta := BuildGenrePrompt(dnaFor, fuseWith, instrumental)
		res.DNA = &dna
		res.SampleCaption = cap
		res.SampleMeta = meta
	}
	return res
}
