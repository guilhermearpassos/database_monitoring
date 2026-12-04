package common_domain

import "time"

type DeadlockCursor struct {
	FileName       string
	FileOffset     int64
	LastOccurredAt time.Time
}

func (c DeadlockCursor) IsZero() bool {
	return c.FileName == "" && c.FileOffset == 0 && c.LastOccurredAt.IsZero()
}

func (c DeadlockCursor) Equal(other DeadlockCursor) bool {
	return c.FileName == other.FileName &&
		c.FileOffset == other.FileOffset &&
		c.LastOccurredAt.Equal(other.LastOccurredAt)
}

type DeadlockReport struct {
	ID               string
	Server           ServerMeta
	OccurredAt       time.Time
	XMLReport        string
	XMLHash          string
	Fingerprint      string
	Pattern          string
	Databases        []string
	VictimSPID       string
	MaxWaitMs        int64
	ProcessCount     int32
	ResourceCount    int32
	QueryHashes        []string
	VictimQueryHashes  []string
	FrameQueryHashes   map[string]string
	PatternOccurrences int32
}
