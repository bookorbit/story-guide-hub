package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestCommunityContributorsAreTop25ByPublicGuides(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	add := func(account GitHubAccount, public int, held bool) {
		t.Helper()
		user, err := s.SignIn(ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		err = s.Publish(ctx, func(tx *Tx) error {
			for i := 0; i < public; i++ {
				bookID, err := tx.NewBook()
				if err != nil {
					return err
				}
				_, _, err = tx.InsertGuide(NewGuide{
					BookID: bookID, UserID: user.ID, Status: Active, Title: "Example",
					ContentHash: fmt.Sprintf("public-%d-%d", user.ID, i), LinesSig: []byte{},
				})
				if err != nil {
					return err
				}
			}
			if held {
				bookID, err := tx.NewBook()
				if err != nil {
					return err
				}
				_, _, err = tx.InsertGuide(NewGuide{
					BookID: bookID, UserID: user.ID, Status: Held, Title: "Under review",
					ContentHash: "held", LinesSig: []byte{},
				})
				return err
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 25; i++ {
		add(GitHubAccount{ID: int64(i + 1), Login: fmt.Sprintf("member-%02d", i)}, 1, i == 0)
	}
	add(GitHubAccount{ID: 26, Login: "zeta"}, 2, false)

	got, err := s.Community(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Publishers != 26 || len(got.Contributors) != 25 {
		t.Fatalf("%d total contributors, %d displayed", got.Publishers, len(got.Contributors))
	}
	if first := got.Contributors[0]; first.Login != "zeta" || first.Guides != 2 {
		t.Fatalf("top contributor: %+v", first)
	}
	for i, contributor := range got.Contributors[1:] {
		if want := fmt.Sprintf("member-%02d", i); contributor.Login != want || contributor.Guides != 1 {
			t.Errorf("contributor %d: %+v, want %s with one public guide", i+2, contributor, want)
		}
	}
}
