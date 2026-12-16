package app

import (
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/music"
	"strconv"
	"testing"
)

type testFriendSharer struct {
	*testNoteSharer
	messages chan [5]string
}

func (s *testFriendSharer) Can(k string) bool {
	return k == "shareFriends" || k == "shareFriend" || s.testNoteSharer.Can(k)
}
func (s *testFriendSharer) ShareFriends(offset int) (music.FriendPage, error) {
	friends := []music.ShareFriend{{ID: "9", Name: "Alice"}}
	for i := 20; i < 50; i++ {
		friends = append(friends, music.ShareFriend{ID: strconv.Itoa(i), Name: "Listener " + strconv.Itoa(i)})
	}
	friends = append(friends, music.ShareFriend{ID: "11", Name: "Bob", Mutual: true})
	return music.FriendPage{Owner: "7", Friends: friends}, nil
}
func (s *testFriendSharer) ShareFriend(owner, target, kind, id, text string) error {
	s.messages <- [5]string{owner, target, kind, id, text}
	return nil
}

// Switching from a note to a private share keeps the draft private to each destination.
func TestAlbumShareFriend(t *testing.T) {
	a := catalogApp()
	ch := posts(a)
	src := &testFriendSharer{&testNoteSharer{Source: a.library.src, sent: make(chan [3]string, 1)}, make(chan [5]string, 1)}
	a.library.src = src
	a.account = &music.Account{ID: "7"}
	a.open(route{page: pageAlbum, id: "8"})
	tt := ui.NewTester(a.view, 880, 700)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Share")
	click("Share to Music Notes")
	click("Write a note…")
	tt.Type("draft")
	click("Back")
	click("Share with NetEase friends")
	until(t, ch, func() bool { return !a.note.loading })
	tt.Frame()
	tt.Scroll(ui.Point{X: 440, Y: 380}, 0, 5000)
	tt.Frame()
	click("Bob")
	click("Back")
	click("Search friends")
	tt.Type("bo")
	tt.Frame()
	click("Bob")
	if len(src.sent)+len(src.messages) != 0 {
		t.Fatal("sent without confirmation")
	}
	click("Add a message…")
	tt.Type("listen")
	click("Send")
	if got := wait(t, src.messages, "message"); got != ([5]string{"7", "11", "album", "8", "listen"}) {
		t.Fatalf("sent %+v", got)
	}
	until(t, ch, func() bool { return !a.note.busy })
	if a.note.open.Peek() || len(src.sent) > 0 {
		t.Fatal("unexpected publication or open dialog")
	}
}
