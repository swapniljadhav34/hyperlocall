package services

import (
	"context"
	"errors"
	"testing"

	"hyperlocall/internal/media"
)

func TestWithPicturesFillsOwnPictures(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	h := &HTTP{Pictures: func(_ context.Context, ids []string) (map[string]*media.View, error) {
		if len(ids) != 1 || ids[0] != id {
			t.Fatalf("asked for %v", ids)
		}
		return map[string]*media.View{id: {ID: id, URL: "https://cdn/x.webp"}}, nil
	}}
	list := []Visible{{Key: "essentials", Categories: []Category{{Key: "fruits", ImageID: &id}, {Key: "dairy"}}}}
	h.withPictures(context.Background(), list)
	if got := list[0].Categories[0].Image; got == nil || got.URL != "https://cdn/x.webp" {
		t.Fatalf("picture not filled: %+v", got)
	}
	if list[0].Categories[1].Image != nil {
		t.Fatal("a category without a picture got one")
	}
}

func TestWithPicturesFailureLeavesNoPictures(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	h := &HTTP{Pictures: func(context.Context, []string) (map[string]*media.View, error) { return nil, errors.New("down") }}
	list := []Visible{{Categories: []Category{{ImageID: &id}}}}
	h.withPictures(context.Background(), list)
	if list[0].Categories[0].Image != nil {
		t.Fatal("expected no picture after a failure")
	}
	(&HTTP{}).withPictures(context.Background(), list) // no Pictures set: nothing happens
}
