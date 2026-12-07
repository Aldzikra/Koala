package cli

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"time"
)

// phase is the kind of work the current turn is doing. It selects the phrase
// shown next to the spinner.
type phase int

const (
	phaseThinking phase = iota
	phaseReading
	phaseWriting
	phaseGitRead
	phaseGitWrite
	phaseGitRemote
	phaseConflict
	phaseReadme
	phaseWaiting
	phaseStopping
)

const (
	statusRotate   = 3 * time.Second
	statusPatience = 15 * time.Second
)

// statusPhrases holds the rotating phrases per language and phase. The text is
// part of the product voice, so it is intentionally kept in one table.
var statusPhrases = map[string]map[phase][]string{
	"en": {
		phaseThinking: {
			"Chewing on eucalyptus…",
			"Pondering on a branch…",
			"Weighing the leaves…",
			"Digesting context…",
			"Sketching a plan…",
			"Hanging around, thinking…",
			"Sorting thoughts in the pouch…",
			"Sniffing out the answer…",
		},
		phaseReading: {
			"Sniffing the code…",
			"Climbing the directory tree…",
			"Scanning leaves…",
			"Reading the bark…",
			"Exploring twigs…",
			"Foraging through files…",
		},
		phaseWriting: {
			"Weaving leaves…",
			"Carving a branch…",
			"Planting new lines…",
			"Tidying the nest…",
			"Writing it down…",
		},
		phaseGitRead: {
			"Tracing the roots…",
			"Counting tree rings…",
			"Reading the trail…",
			"Checking the canopy…",
		},
		phaseGitWrite: {
			"Pruning branches…",
			"Tucking it in the pouch…",
			"Sowing a commit…",
			"Grafting changes…",
			"Bundling leaves…",
		},
		phaseGitRemote: {
			"Gliding to the remote…",
			"Fetching from the forest…",
			"Picking fresh leaves upstream…",
			"Sending it down the trunk…",
		},
		phaseConflict: {
			"Untangling knotted vines…",
			"Untying conflict knots…",
		},
		phaseReadme: {
			"Painting the trail sign…",
			"Surveying the forest…",
			"Writing the field guide…",
		},
		phaseWaiting: {
			"Waiting for your nod…",
			"Paws off until you say so…",
		},
		phaseStopping: {
			"Climbing down gently…",
		},
	},
	"id": {
		phaseThinking: {
			"Mengunyah eucalyptus…",
			"Merenung di dahan…",
			"Menimbang daun…",
			"Mencerna konteks…",
			"Menyusun rencana…",
			"Bergelantung sambil mikir…",
			"Merapikan ide di kantong…",
			"Mengendus jawaban…",
		},
		phaseReading: {
			"Mengendus kode…",
			"Memanjat pohon direktori…",
			"Memindai daun…",
			"Membaca kulit kayu…",
			"Menjelajah ranting…",
			"Mencari makan di antara file…",
		},
		phaseWriting: {
			"Merajut daun…",
			"Memahat dahan…",
			"Menanam baris baru…",
			"Merapikan sarang…",
			"Mencatat…",
		},
		phaseGitRead: {
			"Menelusuri akar…",
			"Menghitung lingkar pohon…",
			"Membaca jejak…",
			"Mengecek kanopi…",
		},
		phaseGitWrite: {
			"Memangkas cabang…",
			"Menyimpan di kantong…",
			"Menyemai commit…",
			"Mencangkok perubahan…",
			"Mengikat daun…",
		},
		phaseGitRemote: {
			"Melayang ke remote…",
			"Memetik dari hutan seberang…",
			"Mengambil daun segar dari upstream…",
			"Mengirim lewat batang…",
		},
		phaseConflict: {
			"Mengurai sulur kusut…",
			"Membuka simpul konflik…",
		},
		phaseReadme: {
			"Melukis papan penunjuk…",
			"Mendata isi hutan…",
			"Menulis buku panduan…",
		},
		phaseWaiting: {
			"Menunggu restumu…",
			"Cakar diam dulu sampai kamu setuju…",
		},
		phaseStopping: {
			"Turun pelan-pelan…",
		},
	},
}

// statusPatience is shown when a phase drags on past statusPatience.
var statusPatiencePhrases = map[string][]string{
	"en": {
		"Still chewing — tough leaf…",
		"Almost there, this branch is long…",
		"Big tree, give me a sec…",
	},
	"id": {
		"Masih mengunyah, daunnya alot…",
		"Sebentar lagi, dahannya panjang…",
		"Pohonnya besar, tunggu sebentar…",
	},
}

// statusPicker chooses and rotates the status phrase. It holds no goroutine:
// rotation is computed from the clock by Text, which View calls each frame.
type statusPicker struct {
	lang    string // en | id | mix
	rng     *rand.Rand
	current string
	last    map[phase]string
	phase   phase
	prev    phase
	since   time.Time
	rotated time.Time
}

func newStatusPicker(lang string, seed int64) *statusPicker {
	return &statusPicker{
		lang: normalizeStatusLang(lang),
		rng:  rand.New(rand.NewPCG(uint64(seed), 0)), //nolint:gosec // display-only phrase choice
		last: map[phase]string{},
	}
}

func normalizeStatusLang(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "id":
		return "id"
	case "mix":
		return "mix"
	default:
		return "en"
	}
}

// Set moves to a phase. Repeating the current phase keeps the phrase stable so
// a stream of tokens does not reshuffle it.
func (s *statusPicker) Set(p phase, now time.Time) {
	if s.lang == "" {
		s.lang = "en"
	}
	if s.rng == nil {
		s.rng = rand.New(rand.NewPCG(0, 0)) //nolint:gosec // display-only phrase choice
	}
	if s.current != "" && p == s.phase {
		return
	}
	if s.current != "" {
		s.prev = s.phase
	}
	s.phase = p
	s.since = now
	s.rotated = now
	s.current = s.pick(now.Sub(s.since) >= statusPatience)
}

// Restore returns to the phase active before the permission dialog opened.
func (s *statusPicker) Restore(now time.Time) {
	if s.phase != phaseWaiting {
		return
	}
	s.phase = s.prev
	s.since = now
	s.rotated = now
	s.current = s.pick(false)
}

// Text rotates the phrase when the current one has been visible long enough.
func (s *statusPicker) Text(now time.Time) string {
	if s.current == "" {
		s.since, s.rotated = now, now
		s.current = s.pick(false)
		return s.current
	}
	if now.Sub(s.rotated) >= statusRotate {
		s.current = s.pick(now.Sub(s.since) >= statusPatience)
		s.rotated = now
	}
	return s.current
}

func (s *statusPicker) pick(patience bool) string {
	pool := s.pool(patience)
	if len(pool) == 0 {
		return ""
	}
	choices := pool
	if last := s.last[s.phase]; last != "" && len(pool) > 1 {
		choices = make([]string, 0, len(pool))
		for _, phrase := range pool {
			if phrase != last {
				choices = append(choices, phrase)
			}
		}
	}
	if len(choices) == 0 {
		choices = pool
	}
	chosen := choices[s.rng.IntN(len(choices))]
	s.last[s.phase] = chosen
	return chosen
}

func (s *statusPicker) pool(patience bool) []string {
	switch s.lang {
	case "id":
		if patience {
			return statusPatiencePhrases["id"]
		}
		return statusPhrases["id"][s.phase]
	case "mix":
		var out []string
		for _, lang := range []string{"en", "id"} {
			if patience {
				out = append(out, statusPatiencePhrases[lang]...)
			} else {
				out = append(out, statusPhrases[lang][s.phase]...)
			}
		}
		return out
	default:
		if patience {
			return statusPatiencePhrases["en"]
		}
		return statusPhrases["en"][s.phase]
	}
}

// phaseForTool maps a tool call to the phase that describes it. Unknown tools
// fall back to thinking rather than inventing a phrase.
func phaseForTool(name string, args json.RawMessage) phase {
	switch name {
	case "read_file", "list_dir", "grep":
		return phaseReading
	case "write_file":
		return phaseWriting
	case "readme_generate":
		return phaseReadme
	case "git_status", "git_diff", "git_log", "git_branches":
		return phaseGitRead
	case "git_add", "git_commit", "git_switch", "git_stash":
		return phaseGitWrite
	case "git_fetch", "git_pull", "git_push":
		return phaseGitRemote
	case "git_ops":
		var in struct {
			Action string `json:"action"`
			Sub    string `json:"sub"`
		}
		_ = json.Unmarshal(args, &in)
		return gitOpsPhase(in.Action, in.Sub)
	}
	return phaseThinking
}

// gitOpsPhase mirrors the read-only/write split of the git_ops tool.
func gitOpsPhase(action, sub string) phase {
	switch strings.TrimSpace(action) {
	case "conflicts":
		return phaseConflict
	case "analyze_diff", "hunks", "split_commits", "pr_summary", "blame_context", "backups":
		return phaseGitRead
	case "branch":
		if sub := strings.TrimSpace(sub); sub == "" || sub == "list" {
			return phaseGitRead
		}
		return phaseGitWrite
	case "stash":
		if sub := strings.TrimSpace(sub); sub == "" || sub == "list" || sub == "show" {
			return phaseGitRead
		}
		return phaseGitWrite
	default:
		return phaseGitWrite
	}
}

// languagePhrases is used by tests to verify the mix mode draws from both
// languages without exposing the whole table shape.
func languagePhrases(lang string, patience bool) []string {
	var out []string
	switch lang {
	case "id":
		if patience {
			return statusPatiencePhrases["id"]
		}
		for _, phrases := range statusPhrases["id"] {
			out = append(out, phrases...)
		}
	case "mix":
		out = append(out, languagePhrases("en", patience)...)
		out = append(out, languagePhrases("id", patience)...)
	default:
		if patience {
			return statusPatiencePhrases["en"]
		}
		for _, phrases := range statusPhrases["en"] {
			out = append(out, phrases...)
		}
	}
	return out
}
