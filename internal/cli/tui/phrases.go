package tui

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
			"Weighing both branches…",
			"Grafting two histories…",
		},
		phaseReadme: {
			"Painting the trail sign…",
			"Surveying the forest…",
			"Writing the field guide…",
		},
		phaseReview: {
			"Sniffing through the diff…",
			"Reading every branch…",
			"Looking for loose bark…",
		},
		phaseGitHub: {
			"Waving at GitHub…",
			"Watching the checks grow…",
			"Polishing the pull request…",
			"Climbing the Actions tree…",
		},
		phaseRefactor: {
			"Measuring the branches…",
			"Untangling the vines…",
			"Pruning dead twigs…",
			"Reshaping the canopy…",
			"Documenting the trail…",
		},
		phaseChecks: {
			"Running the safety net…",
			"Shaking the tree gently…",
			"Testing every branch…",
			"Listening for cracks…",
		},
		phaseWaiting: {
			"Waiting for your nod…",
			"Paws off until you say so…",
		},
		phaseSecurity: {
			"Sniffing for stray keys…",
			"Checking the pouch for secrets…",
			"Guarding the den…",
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
			"Menimbang dua cabang…",
			"Menyambung dua riwayat…",
		},
		phaseReadme: {
			"Melukis papan penunjuk…",
			"Mendata isi hutan…",
			"Menulis buku panduan…",
		},
		phaseReview: {
			"Mengendus diff…",
			"Memeriksa tiap ranting…",
			"Mencari kulit kayu yang lepas…",
		},
		phaseGitHub: {
			"Menyapa GitHub…",
			"Menunggu checks tumbuh…",
			"Merapikan pull request…",
			"Memanjat pohon Actions…",
		},
		phaseRefactor: {
			"Mengukur dahan…",
			"Mengurai sulur…",
			"Memangkas ranting kering…",
			"Merapikan kanopi…",
			"Menulis peta jalan…",
		},
		phaseChecks: {
			"Memasang jaring pengaman…",
			"Menggoyang pohon pelan-pelan…",
			"Menguji setiap cabang…",
			"Mendengar retakan…",
		},
		phaseWaiting: {
			"Menunggu restumu…",
			"Cakar diam dulu sampai kamu setuju…",
		},
		phaseSecurity: {
			"Mengendus kunci yang tercecer…",
			"Memeriksa kantong dari rahasia…",
			"Menjaga sarang…",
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
