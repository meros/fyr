package jobs

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
	"github.com/meros/fyr/internal/slots"
)

func TestV207AHoldThatMeasuredNothingTeachesNothing(t *testing.T) {
	t.Parallel()
	kv := &memKV{}
	kv.SetKV(learn.CostsKey, `{"fyr: make test":{"demand":0,"peak":0,"walls":[60],"runs":9},"fyr: yarn build":{"demand":2,"peak":5,"walls":[60],"runs":3}}`)
	j := &Jobs{KV: kv}
	if _, ok := j.Learned("fyr: make test"); ok {
		t.Fatal("a stored class without measures still counts")
	}
	if l, ok := j.Learned("fyr: yarn build"); !ok || l.Runs != 3 {
		t.Fatalf("%+v %v", l, ok)
	}
	p := slots.New(1)
	p.Acquire("t_a", resource.Test)
	t0 := time.Now()
	j.Tick(nil, nil, p.Snapshot(), nil, nil, t0)
	j.Tick(nil, nil, p.Snapshot(), nil, nil, t0.Add(time.Minute))
	p.Release("t_a")
	j.Tick(nil, nil, p.Snapshot(), nil, nil, t0.Add(2*time.Minute))
	if _, ok := j.Learned("test"); ok {
		t.Fatal("a hold without readings taught its class")
	}
	if len(j.Records()) != 1 {
		t.Fatalf("%+v", j.Records())
	}
}
