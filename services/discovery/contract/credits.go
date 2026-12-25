package contract

type Contributor struct {
	ID       int    `json:"id" minimum:"1" maximum:"2147483647"`
	Name     string `json:"name"`
	Role     string `json:"role,omitempty"`
	Portrait string `json:"portrait,omitempty"`
}

type TitleCredits struct {
	Cast []Contributor `json:"cast" nullable:"false" maxItems:"100"`
	Crew []Contributor `json:"crew" nullable:"false" maxItems:"100"`
}
