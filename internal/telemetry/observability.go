package telemetry

import (
	"bytes"
	"context"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type Observability struct {
	tracer    trace.Tracer
	opCount   *prometheus.CounterVec
	opLatency *prometheus.HistogramVec
}

var (
	defaultObs *Observability
	once       sync.Once
)

func Default() *Observability {
	once.Do(func() {
		obs := &Observability{
			tracer: otel.Tracer("engram"),
			opCount: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "engram_operation_total",
				Help: "Total operation executions by path and status.",
			}, []string{"operation", "status"}),
			opLatency: prometheus.NewHistogramVec(prometheus.HistogramOpts{
				Name:    "engram_operation_duration_seconds",
				Help:    "Operation latency in seconds by path.",
				Buckets: prometheus.DefBuckets,
			}, []string{"operation"}),
		}
		prometheus.MustRegister(obs.opCount, obs.opLatency)
		defaultObs = obs
	})
	return defaultObs
}

func Start(ctx context.Context, spanName string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	if Default() == nil {
		return ctx, trace.SpanFromContext(ctx)
	}
	return Default().tracer.Start(ctx, spanName, trace.WithAttributes(attrs...))
}

func Observe(operation string, started time.Time, err error) {
	if Default() == nil {
		return
	}
	status := "ok"
	if err != nil {
		status = "error"
	}
	Default().opCount.WithLabelValues(operation, status).Inc()
	Default().opLatency.WithLabelValues(operation).Observe(time.Since(started).Seconds())
}

func End(span trace.Span, err error) {
	if span == nil {
		return
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	} else {
		span.SetStatus(codes.Ok, "ok")
	}
	span.End()
}

func GatherPrometheusText() (string, error) {
	mfs, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	enc := expfmt.NewEncoder(&b, expfmt.FmtText)
	for _, mf := range mfs {
		if err := enc.Encode(mf); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}
