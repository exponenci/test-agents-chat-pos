package main

import (
	"reflect"
	"testing"
)

func TestActorIDs_ParsesDistinctConfiguredActors(t *testing.T) {
	got := actorIDs("generalist, finance-advisor,therapist,finance-advisor")
	want := []string{"generalist", "finance-advisor", "therapist"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("actorIDs() = %#v, want %#v", got, want)
	}
}

func TestActorIDs_DefaultsToGeneralist(t *testing.T) {
	if got := actorIDs(""); !reflect.DeepEqual(got, []string{"generalist"}) {
		t.Fatalf("actorIDs() = %#v", got)
	}
}
