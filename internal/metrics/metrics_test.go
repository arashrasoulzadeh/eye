package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestInit(t *testing.T) {
	// Reset prometheus registry for testing
	prometheus.Unregister(StreamQueueDepth)
	prometheus.Unregister(IngestOldestPending)
	prometheus.Unregister(IngestLastDrain)
	prometheus.Unregister(IngestWorkerReady)
	prometheus.Unregister(IngestQuarantinedRows)
	prometheus.Unregister(IngestReceiptLookupIDs)
	prometheus.Unregister(IngestReceiptCleanupDeleted)
	prometheus.Unregister(IngestReceiptCleanupErrors)
	prometheus.Unregister(IngestReceiptCleanupSaturated)
	prometheus.Unregister(IngestSampleRate)
	prometheus.Unregister(HTTPRequestDuration)
	prometheus.Unregister(IngestTotal)
	prometheus.Unregister(IngestLatency)
	prometheus.Unregister(IngestErrorsTotal)
	prometheus.Unregister(HTTPRequestsTotal)
	prometheus.Unregister(HTTPErrorsTotal)
	prometheus.Unregister(StoredEvents)
	prometheus.Unregister(StoredSessions)
	prometheus.Unregister(StoredTenants)
	prometheus.Unregister(StoredBuckets)
	prometheus.Unregister(IntelligenceProfiles)
	prometheus.Unregister(IntelligenceModels)
	prometheus.Unregister(IntelligenceTrainingRuns)
	prometheus.Unregister(IntelligencePipelineActive)
	prometheus.Unregister(IntelligencePipelineFailed)
	prometheus.Unregister(DatabaseRows)
	prometheus.Unregister(HTTPRouteDuration)
	prometheus.Unregister(MLTrainingExamples)
	prometheus.Unregister(MLTrainingPositiveExamples)
	prometheus.Unregister(MLTrainingNegativeExamples)
	prometheus.Unregister(MLAnomalyScoreAverage)
	prometheus.Unregister(MLPredictionConfidenceAverage)
	prometheus.Unregister(IntelligenceDriftScore)
	prometheus.Unregister(IntelligenceCalibrationError)
	prometheus.Unregister(IntelligenceHealth)

	Init()
	if IngestReceiptLookupIDs == nil { t.Fatal("receipt lookup counters not initialized") }

	if StreamQueueDepth == nil {
		t.Fatal("StreamQueueDepth not initialized")
	}
	if IngestSampleRate == nil {
		t.Fatal("IngestSampleRate not initialized")
	}

	// Test that metrics can be set
	StreamQueueDepth.Set(42)
	IngestOldestPending.Set(123)
	IngestLastDrain.Set(456)
	IngestWorkerReady.Set(1)
	IngestQuarantinedRows.Set(2)
	IngestReceiptCleanupDeleted.Add(10)
	IngestReceiptCleanupErrors.Inc()
	IngestReceiptCleanupSaturated.Inc()
	IngestSampleRate.Set(0.5)
}
