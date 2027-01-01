package contract

type StorageCheck struct {
	TotalBytes         uint64  `json:"total_bytes,omitempty" doc:"Library filesystem capacity in bytes."`
	DownloadTotalBytes uint64  `json:"download_total_bytes,omitempty" doc:"Download filesystem capacity in bytes."`
	Configured         bool    `json:"configured"`
	Shared             bool    `json:"shared"`
	Downloads          bool    `json:"downloads"`
	Library            bool    `json:"library"`
	Writable           bool    `json:"writable"`
	Hardlink           bool    `json:"hardlink"`
	Exchange           bool    `json:"exchange"`
	Cleanup            bool    `json:"cleanup"`
	DownloadFreeBytes  *uint64 `json:"download_free_bytes,omitempty"`
	SameFilesystem     *bool   `json:"same_filesystem,omitempty"`
	FreeBytes          *uint64 `json:"free_bytes,omitempty"`
}

// Reserve protects the volumes mounted by Cask, independent of client settings.
type Reserve struct {
	MaxUsedPercent int `json:"max_used_percent,omitempty" minimum:"0" maximum:"100" doc:"Ceiling on total filesystem use, including data outside Cask. Zero disables this limit."`
	MaxUsedGiB     int `json:"max_used_gib,omitempty" minimum:"0" maximum:"1048576" doc:"Absolute ceiling on total filesystem use in GiB. Zero disables this limit."`
	GiB            int `json:"gib" minimum:"0" maximum:"1048576" doc:"Keep at least this many GiB free per managed filesystem. Zero disables this policy."`
}
type ReserveSettings struct {
	Reserve
	Revision int `json:"revision" minimum:"0"`
}
