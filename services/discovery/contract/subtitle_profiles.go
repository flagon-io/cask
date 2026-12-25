package contract

type SubtitleRequirement struct {
	Language string `json:"language" enum:"en,es,fr,de,pt,pt-br,it,nl,sv,da,no,fi,pl,uk,ru,tr,ar,he,hi,ja,ko,zh,zh-hans,zh-hant"`
	Kind     string `json:"kind" enum:"full,accessible,forced"`
}
type SubtitleProfile struct {
	Name  string                `json:"name" minLength:"1" maxLength:"40"`
	Rules []SubtitleRequirement `json:"rules" minItems:"1" maxItems:"5" nullable:"false"`
}
type SubtitleProfileList struct {
	Items []SubtitleProfile `json:"items" maxItems:"12" nullable:"false"`
}
type SubtitleProfiles struct {
	Revision int `json:"revision" minimum:"0"`
	SubtitleProfileList
}
