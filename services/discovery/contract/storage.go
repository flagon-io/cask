package contract

type StorageCheck struct {
	Configured bool    `json:"configured"`
	Shared     bool    `json:"shared"`
	Downloads  bool    `json:"downloads"`
	Library    bool    `json:"library"`
	Writable   bool    `json:"writable"`
	Hardlink   bool    `json:"hardlink"`
	Exchange   bool    `json:"exchange"`
	Cleanup    bool    `json:"cleanup"`
	FreeBytes  *uint64 `json:"free_bytes,omitempty"`
}
