package admin

// Wire shapes of the tie servers' read-only admin endpoints. They are
// declared here, not imported from the tie module, so this app works against
// any server version: a field a server does not send is simply zero. Only the
// fields the app shows are listed.

type wireProcess struct {
	Build struct {
		Version string `json:"version"`
		Commit  string `json:"commit"`
	} `json:"build"`
	UptimeSeconds  int64  `json:"uptime_seconds"`
	HeapAllocBytes uint64 `json:"heap_alloc_bytes"`
	SysBytes       uint64 `json:"sys_bytes"`
	Goroutines     int    `json:"goroutines"`
}

type wireVersion struct {
	Build struct {
		Version string `json:"version"`
	} `json:"build"`
}

// filehost GET /-/admin/stats
type wireFileHost struct {
	Process wireProcess `json:"process"`
	Stores  []struct {
		Name             string `json:"name"`
		Default          bool   `json:"default"`
		Policy           string `json:"policy"`
		RetentionEntries int    `json:"retention_entries"`
		DirBlobs         int    `json:"dir_blobs"`
		Branches         []struct {
			ID            string  `json:"id"`
			Path          string  `json:"path"`
			Mode          string  `json:"mode"`
			Online        bool    `json:"online"`
			OfflineReason string  `json:"offline_reason"`
			SpaceKnown    bool    `json:"space_known"`
			TotalBytes    uint64  `json:"total_bytes"`
			FreeBytes     uint64  `json:"free_bytes"`
			FreeFraction  float64 `json:"free_fraction"`
			Blobs         int64   `json:"blobs"`
			BlobBytes     int64   `json:"blob_bytes"`
			Quarantined   int     `json:"quarantined"`
			Scrub         *struct {
				Complete     bool   `json:"complete"`
				LastComplete string `json:"last_complete"`
				Checked      int64  `json:"checked"`
				Corrupt      int64  `json:"corrupt"`
			} `json:"scrub"`
		} `json:"branches"`
	} `json:"stores"`
	Reaper struct {
		Enabled     bool     `json:"enabled"`
		Passes      int      `json:"passes"`
		LastFinish  string   `json:"last_finish"`
		LastRemoved int      `json:"last_removed"`
		SkippedFor  []string `json:"skipped_for"`
		HeldBy      []string `json:"held_by"`
	} `json:"reaper"`
	Cache *struct {
		MaxBytes int64 `json:"max_bytes"`
		Bytes    int64 `json:"bytes"`
		Hits     int64 `json:"hits"`
		Misses   int64 `json:"misses"`
	} `json:"cache"`
}

// triplestore GET /-/admin/stats
type wireTripleStore struct {
	Process  wireProcess `json:"process"`
	Requests struct {
		MaxConcurrent int `json:"max_concurrent"`
		InFlight      int `json:"in_flight"`
	} `json:"requests"`
	Collections []struct {
		Namespace           string `json:"namespace"`
		Collection          string `json:"collection"`
		OnDisk              bool   `json:"on_disk"`
		ReadOnly            bool   `json:"read_only"`
		Entries             int64  `json:"entries"`
		FileBytes           int64  `json:"file_bytes"`
		Records             int64  `json:"records"`
		Triples             int64  `json:"triples"`
		FreeSlots           int    `json:"free_slots"`
		WriteQueue          int    `json:"write_queue"`
		TripleCacheEntries  int    `json:"triple_cache_entries"`
		TripleCacheCapacity int    `json:"triple_cache_capacity"`
		SearchCacheBytes    int64  `json:"search_cache_bytes"`
		Error               string `json:"error"`
	} `json:"collections"`
}

// tie-smb GET /-/admin/stats (StatusListen)
type wireSMB struct {
	Process wireProcess `json:"process"`
	Share   struct {
		Name     string `json:"name"`
		ListenOn string `json:"listen_on"`
		ReadOnly bool   `json:"read_only"`
		Users    []struct {
			Name string `json:"name"`
			Role string `json:"role"`
		} `json:"users"`
	} `json:"share"`
	TripleStore string `json:"triplestore"`
	FileHost    string `json:"filehost"`
	Cache       struct {
		MaxBytes int64 `json:"max_bytes"`
		Bytes    int64 `json:"bytes"`
		Entries  int   `json:"entries"`
	} `json:"cache"`
	PendingWrites int    `json:"pending_writes"`
	Spooled       int    `json:"spooled"`
	SpoolDir      string `json:"spool_dir"`
}

// Runner replies: Go field names, no json tags.
type wireCapabilities struct {
	Capabilities       []string
	IsAvailable        bool
	QueueLength        int
	ActiveJobs         int
	FreeCPU, TotalCPU  int
	FreeRAMMB          int
	TotalRAMMB         int
	FreeGPU, TotalGPU  int
	Version            string
	DeployedImageCount int
}

type wireJob struct {
	JobID        string
	Handler      string
	JobType      string
	User         string
	Status       string
	Percent      float64
	MemCurrentMB int64
	CreatedUnix  int64
	StartedUnix  int64
	PipelineID   string
}

type wireRunStats struct {
	Running, Queued, Total int
	Succeeded, Failed      int
	Cancelled, OOMKills    int
	SuccessRate            float64
	AvgRuntimeSeconds      float64
	MonthlyUsage           []struct {
		Month string
		Count int
	}
	PopularImages []struct {
		Name  string
		Count int
	}
	MissingBackends []struct{ Backend, Reason string }
}

type wireFleet struct {
	Servers []string
}
