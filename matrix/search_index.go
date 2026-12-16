package matrix

import (
	"strings"
	"sync"
	"unicode"
)

// Local full-text index. The transcript is bounded by maxMessagesPerRoom,
// so a linear scan is already cheap; the inverted index matters when the
// search sheet is open and re-queries on every keystroke. It is derived
// state: every store mutation bumps a version through notify(), and the next
// query rebuilds once instead of trying to patch every write path.

type messageKey struct {
	roomID string
	event  string
}

type searchIndex struct {
	mu      sync.Mutex
	enabled bool
	version uint64 // bumped by notify on every mutation
	built   uint64
	terms   map[string]map[messageKey]bool
}

func indexTokens(text string) []string {
	lower := strings.ToLower(text)
	var words []string
	var word strings.Builder
	var cjk []rune
	flushWord := func() {
		if word.Len() > 0 {
			words = append(words, word.String())
			word.Reset()
		}
	}
	flushCJK := func() {
		// Bigrams keep Chinese/Japanese/Korean text searchable without a
		// word segmenter; a single-character run is kept as-is.
		if len(cjk) == 1 {
			words = append(words, string(cjk))
		}
		for i := 0; i+1 < len(cjk); i++ {
			words = append(words, string(cjk[i:i+2]))
		}
		cjk = nil
	}
	for _, r := range lower {
		switch {
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			flushWord()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			word.WriteRune(r)
		default:
			flushWord()
			flushCJK()
		}
	}
	flushWord()
	flushCJK()
	return words
}

func (s *Store) bumpIndexVersion() {
	s.search.mu.Lock()
	s.search.version++
	s.search.mu.Unlock()
}

// SetSearchIndex turns the derived index on/off. Disabling does not discard
// the map: re-enabling only needs a rebuild if the transcript changed.
func (s *Store) SetSearchIndex(enabled bool) {
	s.search.mu.Lock()
	s.search.enabled = enabled
	s.search.mu.Unlock()
}

func (s *Store) SearchIndexEnabled() bool {
	s.search.mu.Lock()
	defer s.search.mu.Unlock()
	return s.search.enabled
}

// candidateKeys intersects the postings lists for every query token. An
// empty query or an unknown token degrades to an unrestricted candidate set
// so the final substring filter stays authoritative.
func (s *Store) candidateKeys(query string) (map[messageKey]bool, bool) {
	s.search.mu.Lock()
	defer s.search.mu.Unlock()
	if s.search.version != s.search.built {
		s.rebuildIndexLocked()
	}
	tokens := indexTokens(query)
	if len(tokens) == 0 {
		return nil, false
	}
	var out map[messageKey]bool
	for _, tok := range tokens {
		postings := s.search.terms[tok]
		if len(postings) == 0 {
			return nil, false // an unknown term is not a filter, not a "no hits"
		}
		if out == nil {
			out = make(map[messageKey]bool, len(postings))
			for k := range postings {
				out[k] = true
			}
			continue
		}
		for k := range out {
			if !postings[k] {
				delete(out, k)
			}
		}
	}
	return out, out != nil
}

// rebuildIndexLocked must be called with search.mu held. It takes the store
// read lock; no code path holds the store lock while taking search.mu.
func (s *Store) rebuildIndexLocked() {
	terms := make(map[string]map[messageKey]bool)
	s.mu.RLock()
	for roomID, rows := range s.messages {
		for _, m := range rows {
			key := messageKey{roomID: roomID, event: m.ID}
			if key.event == "" {
				key.event = m.TxnID
			}
			seen := map[string]bool{}
			text := m.Body
			if m.Attachment != nil {
				text += " " + m.Attachment.Filename
			}
			for _, tok := range indexTokens(text) {
				if seen[tok] {
					continue
				}
				seen[tok] = true
				if terms[tok] == nil {
					terms[tok] = map[messageKey]bool{}
				}
				terms[tok][key] = true
			}
		}
	}
	s.mu.RUnlock()
	s.search.terms = terms
	s.search.built = s.search.version
}
