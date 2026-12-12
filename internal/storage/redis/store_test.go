package redisstore

import (
	"context"
	"reflect"
	"testing"
	"time"

	"my-go-app/internal/domain"

	"github.com/alicebob/miniredis/v2"
)

func TestRedisIndexAndCache(t *testing.T) {
	server := miniredis.RunT(t)
	ctx := context.Background()
	client, err := NewClient(ctx, server.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	index := NewIndex(client)
	cache := NewCache(client)
	if ready, err := index.Ready(ctx); err != nil || ready {
		t.Fatalf("initial readiness = %v, %v", ready, err)
	}
	if _, err := index.SearchIDs(ctx, []string{"solaris"}); err == nil {
		t.Fatal("search succeeded before the index was ready")
	}

	movies := []domain.Movie{
		{ID: 1, Title: "Solaris", Director: "Andrei Tarkovsky"},
		{ID: 2, Title: "Stalker", Director: "Andrei Tarkovsky"},
		{ID: 3, Title: "Solaris", Director: "Steven Soderbergh"},
	}
	if err := index.Rebuild(ctx, movies); err != nil {
		t.Fatal(err)
	}
	ids, err := index.SearchIDs(ctx, []string{"solaris", "tarkovsky"})
	if err != nil || !reflect.DeepEqual(ids, []int{1}) {
		t.Fatalf("AND search = %v, %v", ids, err)
	}
	ids, err = index.SearchIDs(ctx, []string{"missing"})
	if err != nil || len(ids) != 0 {
		t.Fatalf("unknown term = %v, %v", ids, err)
	}

	if err := cache.Set(ctx, "query", "response", time.Hour); err != nil {
		t.Fatal(err)
	}
	if value, found, err := cache.Get(ctx, "query"); err != nil || !found || value != "response" {
		t.Fatalf("cache hit = %q, %v, %v", value, found, err)
	}
	if ttl := server.TTL(searchCachePrefix + "query"); ttl != time.Hour {
		t.Fatalf("cache TTL = %s", ttl)
	}

	if err := index.Rebuild(ctx, movies[1:]); err != nil {
		t.Fatal(err)
	}
	if _, found, err := cache.Get(ctx, "query"); err != nil || found {
		t.Fatalf("cache after rebuild = %v, %v", found, err)
	}
	if ids, err := index.SearchIDs(ctx, []string{"solaris", "tarkovsky"}); err != nil || len(ids) != 0 {
		t.Fatalf("stale search result = %v, %v", ids, err)
	}
}

func TestRedisDependencyErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := NewClient(ctx, " "); err == nil {
		t.Fatal("empty Redis address accepted")
	}
	server := miniredis.RunT(t)
	client, err := NewClient(ctx, server.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	index := NewIndex(client)
	cache := NewCache(client)

	if ids, err := index.SearchIDs(ctx, nil); err != nil || len(ids) != 0 {
		t.Fatalf("empty search = %v, %v", ids, err)
	}
	if err := cache.Set(ctx, "query", "response", 0); err == nil {
		t.Fatal("zero TTL accepted")
	}
	if err := index.Rebuild(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.SAdd(ctx, indexPrefix+"solaris", "invalid").Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := index.SearchIDs(ctx, []string{"solaris"}); err == nil {
		t.Fatal("invalid indexed film ID accepted")
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cache.Get(ctx, "query"); err == nil {
		t.Fatal("expected cache read error")
	}
	if err := cache.Set(ctx, "query", "response", time.Hour); err == nil {
		t.Fatal("expected cache write error")
	}
	if _, err := index.SearchIDs(ctx, []string{"solaris"}); err == nil {
		t.Fatal("expected index access error")
	}
	if err := index.Rebuild(ctx, nil); err == nil {
		t.Fatal("expected index rebuild error")
	}
}
