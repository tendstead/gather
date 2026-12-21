package store_test

import (
	"context"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/testutil"
	"sync"
	"testing"
)

func TestConcurrentTransactionsAndNotificationDedup(t *testing.T) {
	s := testutil.OpenStore(t)
	uid := domain.ID()
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if e := s.Update(context.Background(), func(st *domain.State) error {
				st.Users = append(st.Users, domain.User{ID: uid, Name: "same"})
				st.Notify(uid, "info", "once", uid, "", "")
				return nil
			}); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	st, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var users, notifications int
	for _, u := range st.Users {
		if u.ID == uid {
			users++
		}
	}
	for _, n := range st.Notifications {
		if n.UserID == uid {
			notifications++
		}
	}
	if users != 20 || notifications != 1 {
		t.Fatalf("lost updates or duplicate notifications: %d %d", users, notifications)
	}
}
