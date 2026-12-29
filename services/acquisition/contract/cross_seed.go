package contract

type CrossSeedSearch struct {
	ClientID   string `json:"client_id" format:"uuid"`
	TransferID string `json:"transfer_id" pattern:"^[a-f0-9]{64}$"`
	SourceID   string `json:"source_id" format:"uuid"`
	Query      string `json:"query" minLength:"2" maxLength:"200"`
}
type CrossSeedCreate struct {
	Search      CrossSeedSearch `json:"search"`
	CandidateID string          `json:"candidate_id" pattern:"^[a-f0-9]{64}$"`
}
type CrossSeedMatch struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	SizeBytes int64  `json:"size_bytes"`
	Files     int    `json:"files"`
}
type CrossSeedMatches struct {
	Items      []CrossSeedMatch `json:"items" nullable:"false"`
	Duplicates int              `json:"duplicates"`
	Inspected  int              `json:"inspected"`
	Limited    bool             `json:"limited"`
}
type CrossSeedJob struct {
	ID          string `json:"id" format:"uuid"`
	CandidateID string `json:"candidate_id"`
	TransferID  string `json:"transfer_id"`
	TargetID    string `json:"target_id"`
	Title       string `json:"title"`
	SourceName  string `json:"source_name"`
	Status      string `json:"status" enum:"verifying,submitted,failed,needs_review"`
	Message     string `json:"message"`
	UpdatedAt   string `json:"updated_at" format:"date-time"`
}
type CrossSeedSource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type CrossSeedOverview struct {
	Sources []CrossSeedSource `json:"sources" nullable:"false"`
	Jobs    []CrossSeedJob    `json:"jobs" nullable:"false"`
}
