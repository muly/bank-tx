package ui

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/muly/api/db"
	banktxapi "github.com/muly/bank-tx/api"
)

// listRecords loads all stored transactions, newest posting date first
// (ties broken by ID for a stable order).
func listRecords(ctx context.Context, store db.Store) ([]banktxapi.TxRecord, error) {
	raw, err := store.Get(ctx, banktxapi.TableName)
	if err != nil {
		return nil, err
	}
	out := make([]banktxapi.TxRecord, 0, len(raw))
	for _, item := range raw {
		rec, ok := item.(db.Record)
		if !ok {
			// Be tolerant of stores that return the bare data payload.
			rec = db.Record{Data: item}
		}
		if rec.Data == nil {
			continue
		}
		var t banktxapi.TxRecord
		if err := convert(rec.Data, &t); err != nil {
			return nil, err
		}
		if t.ID == "" {
			t.ID = rec.Metadata.ID
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].PostingDate != out[j].PostingDate {
			return out[i].PostingDate > out[j].PostingDate
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// getRecord loads one stored transaction. It returns db.ErrNotFound when
// the ID does not exist.
func getRecord(ctx context.Context, store db.Store, id string) (banktxapi.TxRecord, error) {
	data, err := store.GetByID(ctx, banktxapi.TableName, id)
	if err != nil {
		return banktxapi.TxRecord{}, err
	}
	var t banktxapi.TxRecord
	if err := convert(data, &t); err != nil {
		return banktxapi.TxRecord{}, err
	}
	if t.ID == "" {
		t.ID = id
	}
	return t, nil
}

// convert copies a stored payload (usually a map decoded from JSON) into v.
func convert(data any, v any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// filterRecords keeps records matching source (exact, "" = any) and q (a
// case-insensitive substring of description, reference number, address,
// account, section or ID).
func filterRecords(recs []banktxapi.TxRecord, source, q string) []banktxapi.TxRecord {
	q = strings.ToLower(strings.TrimSpace(q))
	out := make([]banktxapi.TxRecord, 0, len(recs))
	for _, r := range recs {
		if source != "" && string(r.Source) != source {
			continue
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{r.Description, r.ReferenceNumber, r.Address, r.Account, r.Section, r.ID}, "\n"))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}
