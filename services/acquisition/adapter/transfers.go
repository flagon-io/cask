package adapter

import "math"

const maxTransfers = 100

func notNegative(n *int64) *int64 {
	if n == nil || *n < 0 {
		return nil
	}
	return n
}
func progress(n *float64) *float64 {
	if n == nil || math.IsNaN(*n) || math.IsInf(*n, 0) || *n < 0 || *n > 1 {
		return nil
	}
	return n
}
func eta(n *int64) *int64 {
	if n == nil || *n < 0 || *n >= 8640000 {
		return nil
	}
	return n
}

func observed(protocol, id, title, status string, p *float64, size, rate, remaining *int64) Transfer {
	return Transfer{Identity: id, Protocol: protocol, Title: title, Status: status, Progress: progress(p), SizeBytes: notNegative(size), DownloadBytesPerSecond: notNegative(rate), ETASeconds: eta(remaining)}
}

func observedTorrent(id, title, status string, p *float64, size, rate, remaining, upload, uploaded *int64, ratio *float64) Transfer {
	t := observed("torrent", id, title, status, p, size, rate, remaining)
	t.UploadBytesPerSecond = notNegative(upload)
	t.UploadedBytes = notNegative(uploaded)
	if ratio != nil && *ratio >= 0 && !math.IsInf(*ratio, 0) {
		t.ShareRatio = ratio
	}
	return t
}
