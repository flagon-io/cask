// Package contract is the HTTP representation of media discovery and requests.
package contract

type Media struct {
	Kind          string `json:"kind" enum:"movie,series"`
	TMDBID        int    `json:"tmdbId" minimum:"1"`
	Title         string `json:"title"`
	Year          string `json:"year,omitempty"`
	Overview      string `json:"overview,omitempty"`
	PosterURL     string `json:"posterUrl,omitempty"`
	RequestStatus string `json:"requestStatus,omitempty" enum:"pending,approved" doc:"Active Cask request status, without requester identity"`
}
type SearchResult struct {
	Items      []Media `json:"items"`
	Page       int     `json:"page"`
	TotalPages int     `json:"totalPages"`
}
type Settings struct {
	Configured bool `json:"configured"`
}
type SettingsInput struct {
	Token string `json:"token" maxLength:"4096" writeOnly:"true" doc:"TMDB API Read Access Token; empty clears the saved token"`
}
type RequestInput struct {
	Kind   string `json:"kind" enum:"movie,series"`
	TMDBID int    `json:"tmdbId" minimum:"1" maximum:"2147483647"`
}
type Request struct {
	ID          string `json:"id"`
	Media       Media  `json:"media"`
	RequestedBy string `json:"requestedBy"`
	Status      string `json:"status" enum:"pending,approved,declined,cancelled"`
	CreatedAt   string `json:"createdAt" format:"date-time"`
	UpdatedAt   string `json:"updatedAt" format:"date-time"`
}
type RequestList struct {
	Items  []Request `json:"items"`
	Total  int       `json:"total"`
	Offset int       `json:"offset"`
	Limit  int       `json:"limit"`
}
type Decision struct {
	Status string `json:"status" enum:"approved,declined,cancelled"`
}
