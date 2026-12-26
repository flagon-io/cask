package contract

type ConversationWrite struct {
	ID       string `json:"id" format:"uuid" doc:"Client UUIDv7, reused on retry."`
	Revision int    `json:"revision" minimum:"0"`
	Action   string `json:"action" enum:"comment,report,resolve"`
	Category string `json:"category,omitempty" enum:"playback,audio,subtitles,file,other"`
	Text     string `json:"text" maxLength:"1000"`
}

type ConversationEntry struct {
	ConversationWrite
	CreatedAt string `json:"created_at" format:"date-time"`
	Mine      bool   `json:"mine"`
	Admin     bool   `json:"admin"`
}

type RequestActivity struct {
	Action string `json:"action" enum:"submitted,approved,declined,cancelled"`
	Role   string `json:"role,omitempty" enum:"requester,admin,automatic"`
	At     string `json:"at" format:"date-time"`
}

type RequestConversation struct {
	Fulfillment []FulfillmentMilestone `json:"fulfillment,omitempty" maxItems:"50" doc:"Recent changes to this request's own fulfillment job in chronological order."`
	Activity    []RequestActivity      `json:"activity" nullable:"false" maxItems:"3"`
	Revision    int                    `json:"revision"`
	OpenIssue   string                 `json:"open_issue,omitempty" enum:"playback,audio,subtitles,file,other"`
	Items       []ConversationEntry    `json:"items" nullable:"false" maxItems:"100"`
}
