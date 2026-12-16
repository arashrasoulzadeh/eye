package service

import "math"

type supervisedQuality struct {
	Samples                                     int
	Accuracy, Precision, Recall, F1, Brier, ECE float64
}

type calibrationBin struct {
	count, positives int
	probabilitySum   float64
}

type supervisedQualityAccumulator struct {
	samples, tp, tn, fp, fn int
	squaredError            float64
	bins                    [10]calibrationBin
}

func (q *supervisedQualityAccumulator) add(probability float64, actual bool) bool {
	if !(probability >= 0 && probability <= 1) {
		return false
	}
	q.samples++
	outcome := 0.0
	if actual {
		outcome = 1
	}
	diff := probability - outcome
	q.squaredError += diff * diff
	bin := &q.bins[min(9, int(probability*10))]
	bin.count++
	bin.probabilitySum += probability
	if actual {
		bin.positives++
	}
	predicted := probability >= .5
	switch {
	case predicted && actual:
		q.tp++
	case predicted && !actual:
		q.fp++
	case !predicted && actual:
		q.fn++
	default:
		q.tn++
	}
	return true
}

// result reports metrics over the same successfully scored label rows.
// Calibration uses observed outcome frequency, not an assumed 50% rate.
func (q *supervisedQualityAccumulator) result() (supervisedQuality, bool) {
	if q.samples == 0 {
		return supervisedQuality{}, false
	}
	total := float64(q.samples)
	r := supervisedQuality{Samples: q.samples, Accuracy: float64(q.tp+q.tn) / total, Brier: q.squaredError / total}
	if q.tp+q.fp > 0 {
		r.Precision = float64(q.tp) / float64(q.tp+q.fp)
	}
	if q.tp+q.fn > 0 {
		r.Recall = float64(q.tp) / float64(q.tp+q.fn)
	}
	if r.Precision+r.Recall > 0 {
		r.F1 = 2 * r.Precision * r.Recall / (r.Precision + r.Recall)
	}
	for _, bin := range q.bins {
		r.ECE += math.Abs(bin.probabilitySum-float64(bin.positives)) / total
	}
	return r, true
}
