// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

// Push for other apps (UnifiedPush). A registration is an address at this server that belongs to one device; a message
// sent there is kept until the device says it has it, or until the time its sender gave it is over. The message is kept as
// it came: the server cannot read it (its sender encrypted it for the app) and nothing here looks into it.

// PushMsg is a message kept for a device.
type PushMsg struct {
	ID      int64
	Reg     string
	Body    []byte
	Urgency int
}

// PushAdd makes a registration of a device. [vapid] is the key its sender must sign with, or "".
func (s *Store) PushAdd(id, dev, vapid string) error {
	_, err := s.db.Exec(`INSERT INTO push_regs(id,dev,vapid,created) VALUES(?,?,?,?)`, id, dev, vapid, nowUnix())
	return err
}

// PushReg finds a registration: the device it belongs to and the key of its sender.
func (s *Store) PushReg(id string) (dev, vapid string, ok bool) {
	err := s.db.QueryRow(`SELECT dev,COALESCE(vapid,'') FROM push_regs WHERE id=?`, id).Scan(&dev, &vapid)
	return dev, vapid, err == nil
}

// PushRegs lists the registrations of a device.
func (s *Store) PushRegs(dev string) []string {
	out := []string{}
	rows, err := s.db.Query(`SELECT id FROM push_regs WHERE dev=? ORDER BY created,id`, dev)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

// PushRemove takes a registration of a device away, with what was kept for it. Its address is unknown from then on.
func (s *Store) PushRemove(dev, id string) bool {
	res, err := s.db.Exec(`DELETE FROM push_regs WHERE id=? AND dev=?`, id, dev)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		s.db.Exec(`DELETE FROM push_msgs WHERE reg=?`, id)
	}
	return n > 0
}

// PushForget takes every registration of a device away (the device was removed).
func (s *Store) PushForget(dev string) {
	s.db.Exec(`DELETE FROM push_msgs WHERE reg IN (SELECT id FROM push_regs WHERE dev=?)`, dev)
	s.db.Exec(`DELETE FROM push_regs WHERE dev=?`, dev)
}

// PushKeep keeps a message for a registration until [expires]. One with the same [topic] takes the place of the one
// kept before. No more than [perReg] are kept for a registration and [perDev] for its device: the oldest go.
func (s *Store) PushKeep(reg, dev string, body []byte, topic string, urgency int, expires int64, perReg, perDev int) (int64, error) {
	if topic != "" {
		s.db.Exec(`DELETE FROM push_msgs WHERE reg=? AND topic=?`, reg, topic)
	}
	var id int64
	if err := s.insertID(&id, `INSERT INTO push_msgs(reg,body,topic,urgency,expires) VALUES(?,?,?,?,?)`, reg, body, topic, urgency, expires); err != nil {
		return 0, err
	}
	var cut int64
	if s.db.QueryRow(`SELECT id FROM push_msgs WHERE reg=? ORDER BY id DESC LIMIT 1 OFFSET ?`, reg, perReg).Scan(&cut) == nil {
		s.db.Exec(`DELETE FROM push_msgs WHERE reg=? AND id<=?`, reg, cut)
	}
	if s.db.QueryRow(`SELECT m.id FROM push_msgs m JOIN push_regs r ON r.id=m.reg WHERE r.dev=? ORDER BY m.id DESC LIMIT 1 OFFSET ?`, dev, perDev).Scan(&cut) == nil {
		for _, r := range s.PushRegs(dev) {
			s.db.Exec(`DELETE FROM push_msgs WHERE reg=? AND id<=?`, r, cut)
		}
	}
	return id, nil
}

// PushKept lists what is kept for a device, oldest first. What is past its time at [now] is dropped first.
func (s *Store) PushKept(dev string, now int64) []PushMsg {
	s.db.Exec(`DELETE FROM push_msgs WHERE expires<?`, now)
	rows, err := s.db.Query(`SELECT m.id,m.reg,m.body,COALESCE(m.urgency,0) FROM push_msgs m JOIN push_regs r ON r.id=m.reg WHERE r.dev=? ORDER BY m.id`, dev)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []PushMsg
	for rows.Next() {
		var m PushMsg
		if rows.Scan(&m.ID, &m.Reg, &m.Body, &m.Urgency) == nil {
			out = append(out, m)
		}
	}
	return out
}

// PushDone forgets messages a device has: only its own.
func (s *Store) PushDone(dev string, ids []int64) {
	for _, id := range ids {
		s.db.Exec(`DELETE FROM push_msgs WHERE id=? AND reg IN (SELECT id FROM push_regs WHERE dev=?)`, id, dev)
	}
}

// PushCount says how many registrations a device has.
func (s *Store) PushCount(dev string) int {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM push_regs WHERE dev=?`, dev).Scan(&n)
	return n
}
