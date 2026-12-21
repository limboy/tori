// Package cloudsync bridges the private CloudKit database. Asset paths are
// temporary files in a per-operation directory owned by the caller.
package cloudsync

import "context"

//mygo:native
type Cloud interface {
	Account(ctx context.Context) (string, error)
	Fetch(ctx context.Context, account string, token []byte, directory string) (Page, error)
	Save(ctx context.Context, account string, record Record) ([]byte, error)
	// SaveProfile replaces the profile record other devices show: Payload
	// and Assets; Name and System are unused.
	SaveProfile(ctx context.Context, account string, record Record) error
	FetchTags(ctx context.Context, account string, token []byte) (Page, error)
	SaveTag(ctx context.Context, account string, record Record) ([]byte, error)
}

type Record struct {
	Name    string
	Payload []byte
	Assets  []string
	System  []byte
}

type Page struct {
	Records []Record
	Token   []byte
	More    bool
	Expired bool
}
