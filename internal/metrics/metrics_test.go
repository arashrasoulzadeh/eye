package metrics

import (
	"testing"
	"sync"
	dto "github.com/prometheus/client_model/go"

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

func TestHTTPRequestCountersExposeLiveValues(t *testing.T) {
	beforeTotal,beforeErrors:=HTTPRequestSnapshot()
	RecordHTTPRequest(200)
	RecordHTTPRequest(503)
	total,errors:=HTTPRequestSnapshot()
	if total-beforeTotal!=2||errors-beforeErrors!=1{t.Fatalf("unexpected snapshot: %d %d",total,errors)}
	for _,tc:=range []struct{ metric prometheus.Metric; want int64 }{
		{HTTPRequestsTotal,total},{HTTPErrorsTotal,errors},
	}{
		var result dto.Metric
		if err:=tc.metric.Write(&result);err!=nil{t.Fatal(err)}
		if result.Counter==nil||result.GetCounter().GetValue()!=float64(tc.want){
			t.Fatalf("live counter=%v want %d",result.Counter,tc.want)
		}
	}
}

func TestHTTPRequestSnapshotConcurrent(t *testing.T){
	beforeTotal,beforeErrors:=HTTPRequestSnapshot()
	var wg sync.WaitGroup
	for i:=0;i<8;i++{
		wg.Add(1)
		go func(){
			defer wg.Done()
			for j:=0;j<1000;j++{RecordHTTPRequest(503);RecordHTTPRequest(200)}
		}()
	}
	for i:=0;i<10000;i++{
		total,errors:=HTTPRequestSnapshot()
		if errors>total||errors<0||total<beforeTotal||errors<beforeErrors{t.Errorf("incoherent snapshot: %d %d",total,errors);break}
	}
	wg.Wait()
	total,errors:=HTTPRequestSnapshot()
	if total-beforeTotal!=16000||errors-beforeErrors!=8000{t.Fatalf("lost counts: %d %d",total-beforeTotal,errors-beforeErrors)}
}
