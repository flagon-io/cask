package adapter

import (
	"encoding/json"
	"testing"
)

func TestShelfFileEvidence(t *testing.T) {
	const full = `{"state":"Seeding","is_finished":true,"progress":100,"save_path":"/jobs/verified","files":[{"path":"Album/02.flac","size":20,"index":1},{"path":"Album/01.flac","size":10,"index":0}],"file_progress":[1,1],"file_priorities":[1,1]}`
	read := func() delugeStatus {
		var row delugeStatus
		if err := json.Unmarshal([]byte(full), &row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	files, err := read().shelfFiles("/jobs/verified")
	if err != nil || ShelfFingerprint(files) != ShelfFingerprint(map[string]int64{"Album/01.flac": 10, "Album/02.flac": 20}) {
		t.Fatal(files, err)
	}
	for _, mutate := range []func(*delugeStatus){
		func(r *delugeStatus) { r.Directory = "/other" },
		func(r *delugeStatus) { *r.Finished = false },
		func(r *delugeStatus) { r.State = "Downloading" },
		func(r *delugeStatus) { r.FileProgress[0] = 0.99 },
		func(r *delugeStatus) { *r.FilePriorities[0] = 0 },
		func(r *delugeStatus) { r.Files[0].Path = "../other.flac" },
		func(r *delugeStatus) { r.Files[0].Index = r.Files[1].Index },
	} {
		r := read()
		mutate(&r)
		if _, err := r.shelfFiles("/jobs/verified"); err == nil {
			t.Fatal("accepted unsafe completion")
		}
	}
}
