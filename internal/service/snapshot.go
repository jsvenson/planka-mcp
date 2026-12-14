package service

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/sierikov/planka-mcp/internal/planka"
)

// archiveWord is the reserved list name that stands for the board's archive.
const archiveWord = "archive"

// boardSnapshot is a board as Planka returned it, indexed for the lookups the
// services need: list, label and user by name, and a card's short summary.
// Archived cards are not part of it.
type boardSnapshot struct {
	resp      *planka.BoardResponse
	project   string
	labels    map[string]planka.Label
	users     map[string]planka.User
	cards     map[string]planka.Card
	lists     map[string]planka.List
	cardLabel map[string][]string // card ID -> label IDs
	cardUser  map[string][]string // card ID -> user IDs
	cardTasks map[string][]planka.Task
}

// newSnapshot indexes a board response. The project's name comes from the
// response too: Planka includes the board's project with it.
func newSnapshot(r *planka.BoardResponse) *boardSnapshot {
	inc := r.Included
	var project string
	for _, p := range inc.Projects {
		if p.ID == r.Item.ProjectID {
			project = p.Name
		}
	}
	s := &boardSnapshot{
		resp:      r,
		project:   project,
		labels:    make(map[string]planka.Label, len(inc.Labels)),
		users:     make(map[string]planka.User, len(inc.Users)),
		cards:     make(map[string]planka.Card, len(inc.Cards)),
		lists:     make(map[string]planka.List, len(inc.Lists)),
		cardLabel: map[string][]string{},
		cardUser:  map[string][]string{},
		cardTasks: map[string][]planka.Task{},
	}
	for _, l := range inc.Labels {
		s.labels[l.ID] = l
	}
	for _, u := range inc.Users {
		s.users[u.ID] = u
	}
	for _, c := range inc.Cards {
		s.cards[c.ID] = c
	}
	for _, l := range inc.Lists {
		s.lists[l.ID] = l
	}
	for _, cl := range inc.CardLabels {
		s.cardLabel[cl.CardID] = append(s.cardLabel[cl.CardID], cl.LabelID)
	}
	for _, m := range inc.CardMemberships {
		s.cardUser[m.CardID] = append(s.cardUser[m.CardID], m.UserID)
	}
	taskListCard := make(map[string]string, len(inc.TaskLists))
	for _, tl := range inc.TaskLists {
		taskListCard[tl.ID] = tl.CardID
	}
	for _, t := range inc.Tasks {
		if cardID, ok := taskListCard[t.TaskListID]; ok {
			s.cardTasks[cardID] = append(s.cardTasks[cardID], t)
		}
	}
	return s
}

// scope names the board in error messages.
func (s *boardSnapshot) scope() string {
	return fmt.Sprintf("board %q", s.resp.Item.Name)
}

// kanbanLists returns the lists that show as columns, active and closed, in
// the order Planka's UI shows them: by position, then by ID length and ID.
// Archive and trash are left out.
func (s *boardSnapshot) kanbanLists() []planka.List {
	var out []planka.List
	for _, l := range s.resp.Included.Lists {
		if l.Type == "active" || l.Type == "closed" {
			out = append(out, l)
		}
	}
	slices.SortStableFunc(out, func(a, b planka.List) int {
		return cmp.Or(comparePosition(a.Position, b.Position), cmp.Compare(len(a.ID), len(b.ID)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// comparePosition orders positions ascending, a missing one last.
func comparePosition(a, b *float64) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	default:
		return cmp.Compare(*a, *b)
	}
}

// archiveList returns the board's archive list, or nil if it has none.
func (s *boardSnapshot) archiveList() *planka.List {
	for _, l := range s.resp.Included.Lists {
		if l.Type == archiveWord {
			return &l
		}
	}
	return nil
}

// kanbanListByName finds a kanban list by ID, or else by name; see matchName
// for the rules.
func (s *boardSnapshot) kanbanListByName(name string) (planka.List, error) {
	return matchName("list", name, s.scope(), s.kanbanLists(), listLabel, listID)
}

// listByName finds a list by name. Besides the kanban lists it accepts two
// names for the board's archive list: "(archived)", which results show an
// archived card in, and the reserved word "archive", but that only when no
// kanban list is called exactly that: a real column named "Archive" wins.
func (s *boardSnapshot) listByName(name string) (planka.List, error) {
	n := normalize(name)
	if n == archivedList || n == archiveWord && !slices.ContainsFunc(s.kanbanLists(), func(l planka.List) bool {
		return normalize(listLabel(l)) == archiveWord
	}) {
		if a := s.archiveList(); a != nil {
			return *a, nil
		}
	}
	return s.kanbanListByName(name)
}

// labelByName finds a label by ID, or else by its display name.
func (s *boardSnapshot) labelByName(name string) (planka.Label, error) {
	return matchName("label", name, s.scope(), s.sortedLabels(), labelName, labelID)
}

// userByName finds a user by ID, username or full name, in that order. "me"
// is the user meID.
func (s *boardSnapshot) userByName(name, meID string) (planka.User, error) {
	q := normalize(name)
	if q == "me" {
		if u, ok := s.users[meID]; ok {
			return u, nil
		}
		return planka.User{ID: meID}, nil
	}
	users := s.resp.Included.Users
	for _, u := range users {
		if q != "" && normalize(u.Username) == q {
			return u, nil
		}
	}
	return matchName("user", name, s.scope(), users, userName, userID)
}

func listID(l planka.List) string   { return l.ID }
func labelID(l planka.Label) string { return l.ID }
func userID(u planka.User) string   { return u.ID }

func (s *boardSnapshot) sortedLabels() []planka.Label {
	out := slices.Clone(s.resp.Included.Labels)
	slices.SortStableFunc(out, func(a, b planka.Label) int { return cmp.Compare(a.Position, b.Position) })
	return out
}

// listLabel is a list's name; the archive and trash lists have none, so they
// go by their type.
func listLabel(l planka.List) string {
	if l.Name != nil {
		return *l.Name
	}
	return l.Type
}

// shownList is the list a card is shown in: the list's name, except that an
// archived card shows in "(archived)" and a card in the trash in "Trash".
func shownList(l planka.List) string {
	switch l.Type {
	case archiveWord:
		return archivedList
	case "trash":
		return "Trash"
	}
	return listLabel(l)
}

// labelName is a label's display name: its name, or its colour for a label
// that has no name.
func labelName(l planka.Label) string {
	if l.Name != nil && strings.TrimSpace(*l.Name) != "" {
		return *l.Name
	}
	return l.Color
}

// userName is a user's display name: the full name, or the username.
func userName(u planka.User) string {
	if strings.TrimSpace(u.Name) != "" {
		return u.Name
	}
	return u.Username
}

// summary builds the short form of a card on this board. An unknown card
// yields a summary that holds only its ID.
func (s *boardSnapshot) summary(cardID string) CardSummary {
	c, ok := s.cards[cardID]
	if !ok {
		return CardSummary{ID: cardID}
	}
	out := CardSummary{
		ID:            c.ID,
		Title:         c.Name,
		Board:         s.resp.Item.Name,
		Due:           c.DueDate,
		DueCompleted:  c.IsDueCompleted != nil && *c.IsDueCompleted,
		CommentsTotal: c.CommentsTotal,
	}
	if l, ok := s.lists[c.ListID]; ok {
		out.List = shownList(l)
	}
	labels := make([]planka.Label, 0, len(s.cardLabel[c.ID]))
	for _, id := range s.cardLabel[c.ID] {
		if l, ok := s.labels[id]; ok {
			labels = append(labels, l)
		}
	}
	slices.SortStableFunc(labels, func(a, b planka.Label) int { return cmp.Compare(a.Position, b.Position) })
	for _, l := range labels {
		out.Labels = append(out.Labels, labelName(l))
	}
	for _, id := range s.cardUser[c.ID] {
		if u, ok := s.users[id]; ok {
			out.Assignees = append(out.Assignees, userName(u))
		}
	}
	for _, t := range s.cardTasks[c.ID] {
		out.TasksTotal++
		if t.IsCompleted {
			out.TasksDone++
		}
	}
	return out
}

// cardsIn returns the summaries of the cards in a list, by position.
func (s *boardSnapshot) cardsIn(listID string) []CardSummary {
	var cards []planka.Card
	for _, c := range s.resp.Included.Cards {
		if c.ListID == listID {
			cards = append(cards, c)
		}
	}
	slices.SortStableFunc(cards, func(a, b planka.Card) int { return comparePosition(a.Position, b.Position) })
	out := make([]CardSummary, len(cards))
	for i, c := range cards {
		out[i] = s.summary(c.ID)
	}
	return out
}

// board returns the domain board with every kanban list.
// cardsWithLabel is the cards in the board's lists that have the label, in
// board order.
func (s *boardSnapshot) cardsWithLabel(labelID string) []CardSummary {
	var out []CardSummary
	for _, l := range s.kanbanLists() {
		for _, c := range s.cardsIn(l.ID) {
			if slices.Contains(s.cardLabel[c.ID], labelID) {
				out = append(out, c)
			}
		}
	}
	return out
}

func (s *boardSnapshot) board() *Board {
	return s.boardOf(s.kanbanLists())
}

// boardOf returns the domain board with only the given lists.
func (s *boardSnapshot) boardOf(lists []planka.List) *Board {
	b := &Board{
		ID:      s.resp.Item.ID,
		Name:    s.resp.Item.Name,
		Project: s.project,
		Lists:   make([]List, len(lists)),
	}
	for i, l := range lists {
		b.Lists[i] = List{ID: l.ID, Name: listLabel(l), Color: deref(l.Color), Closed: l.Type == "closed", Cards: s.cardsIn(l.ID)}
	}
	for _, l := range s.sortedLabels() {
		b.Labels = append(b.Labels, BoardLabel{Name: deref(l.Name), Color: l.Color})
	}
	for _, m := range s.resp.Included.BoardMemberships {
		if u, ok := s.users[m.UserID]; ok {
			b.Members = append(b.Members, userName(u))
		}
	}
	return b
}
