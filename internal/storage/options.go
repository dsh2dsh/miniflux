package storage

type Option func(s *Storage)

func WithNewDedup() Option {
	return func(s *Storage) { s.WithDedup(NewDedupEntries()) }
}

func WithoutDedup() Option {
	return func(s *Storage) { s.WithDedup(nil) }
}

func (self *Storage) WithDedup(d *DedupEntries) *Storage {
	self.dedup = d
	return self
}

func (self *Storage) DedupEntries() *DedupEntries { return self.dedup }
