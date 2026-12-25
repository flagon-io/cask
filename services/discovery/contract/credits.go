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

type PersonDetails struct {
	Contributor
	Biography  string `json:"biography,omitempty" maxLength:"8000"`
	Department string `json:"department,omitempty"`
	Birthplace string `json:"birthplace,omitempty"`
	Birthday   string `json:"birthday,omitempty" format:"date"`
	Deathday   string `json:"deathday,omitempty" format:"date"`
}

type Trailer struct {
	VideoID   string `json:"video_id" pattern:"^[a-zA-Z0-9_-]{11}$" doc:"YouTube video ID from an official trailer or teaser."`
	Name      string `json:"name"`
	Type      string `json:"type" enum:"Trailer,Teaser"`
	Published string `json:"published,omitempty" format:"date"`
}

type TitleTrailers struct {
	Items []Trailer `json:"items" nullable:"false" maxItems:"12"`
}
