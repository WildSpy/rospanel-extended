package store

import (
	"database/sql"
	"encoding/json"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

func decodeCDN(id int64, raw string) (*model.CDNCascade, error) {
	var c model.CDNCascade
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return nil, err
	}
	c.ID = id
	c.InboundID = -id // virtual, never a row in inbounds
	return &c, nil
}

func (s *Store) CDNCascades() ([]model.CDNCascade, error) {
	rows, err := s.rdb.Query("SELECT id,config FROM cdn_cascades ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.CDNCascade{}
	for rows.Next() {
		var id int64
		var raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		c, err := decodeCDN(id, raw)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// SaveCDN publishes the route, bridge, front and subscription in one write.
func (s *Store) SaveCDN(c model.CDNCascade) (*model.CDNCascade, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var id int64
	if c.ID == 0 {
		err = s.db.QueryRow("INSERT INTO cdn_cascades(config) VALUES (?) RETURNING id", string(raw)).Scan(&id)
	} else {
		err = s.db.QueryRow("UPDATE cdn_cascades SET config=? WHERE id=? AND entry_node_id=? AND exit_node_id=? AND json_extract(config,'$.bridge')=? RETURNING id", string(raw), c.ID, c.EntryNodeID, c.ExitNodeID, c.Bridge).Scan(&id)
	}
	if err != nil {
		return nil, err
	}
	return decodeCDN(id, string(raw))
}

func (s *Store) DeleteCDN(id int64) error {
	res, err := s.db.Exec("DELETE FROM cdn_cascades WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
