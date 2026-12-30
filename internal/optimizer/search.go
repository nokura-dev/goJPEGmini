package optimizer

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/nokura-dev/goJPEGmini/internal/codec"
)

type candidateKey struct {
	sub      codec.Subsampling
	quality  int
	distKey  int // rounded distance * 10000 for deduplication
	useDist  bool
}

// SearchResult holds the chosen candidate and evaluation metadata.
type SearchResult struct {
	Best      Candidate
	TargetMet bool
	Attempts  int
	Warnings  []string
}

// SearchBestCandidate evaluates JPEG candidates encoded from the same lossless reference
// across 4:4:4 and 4:2:0 subsampling modes using binary + neighborhood search.
// When opts.UseDistance is true, it performs continuous floating-point --distance search.
// When opts.Prefer444 is true, it prioritizes 4:4:4 subsampling.
func SearchBestCandidate(
	ctx context.Context,
	referencePath string,
	workDir string,
	encoder codec.Encoder,
	evaluator codec.QualityEvaluator,
	opts OptimizeOptions,
	progress ProgressFunc,
) (SearchResult, error) {
	return SearchBestCandidateWithButteraugli(ctx, referencePath, workDir, encoder, evaluator, nil, opts, progress)
}

// SearchBestCandidateWithButteraugli runs candidate search with an optional Butteraugli secondary evaluator.
func SearchBestCandidateWithButteraugli(
	ctx context.Context,
	referencePath string,
	workDir string,
	encoder codec.Encoder,
	evaluator codec.QualityEvaluator,
	butteraugli codec.QualityEvaluator,
	opts OptimizeOptions,
	progress ProgressFunc,
) (SearchResult, error) {
	opts = opts.WithDefaults()
	if encoder == nil {
		return SearchResult{}, fmt.Errorf("encoder is nil")
	}
	if evaluator == nil {
		return SearchResult{}, fmt.Errorf("evaluator is nil")
	}

	evaluated := make(map[candidateKey]Candidate)
	attempted := make(map[candidateKey]bool)
	var warnings []string
	totalAttempts := 0

	var bestMeeting *Candidate
	var bestOverall *Candidate

	pruneUnused := func(keepA, keepB *Candidate, currentPath string) {
		if currentPath == "" {
			return
		}
		if keepA != nil && keepA.Path == currentPath {
			return
		}
		if keepB != nil && keepB.Path == currentPath {
			return
		}
		_ = os.Remove(currentPath)
	}

	recordCandidate := func(c Candidate) {
		prevMeeting := bestMeeting
		prevOverall := bestOverall
		meetsButter := opts.MaxButteraugli <= 0 || c.ButteraugliDistance == 0 || c.ButteraugliDistance <= opts.MaxButteraugli
		if c.Score >= opts.TargetScore && meetsButter {
			if bestMeeting == nil || isBetterMeeting(c, *bestMeeting, opts.Prefer444) {
				cp := c
				bestMeeting = &cp
			}
		}
		if bestOverall == nil || isBetterOverall(c, *bestOverall, opts.Prefer444) {
			cp := c
			bestOverall = &cp
		}
		// Immediately prune non-best temp files to bound temporary disk usage.
		if prevMeeting != nil {
			pruneUnused(bestMeeting, bestOverall, prevMeeting.Path)
		}
		if prevOverall != nil {
			pruneUnused(bestMeeting, bestOverall, prevOverall.Path)
		}
		pruneUnused(bestMeeting, bestOverall, c.Path)
	}

	tryEncode := func(sub codec.Subsampling, q int, dist float64, useDist bool) (Candidate, bool, error) {
		if err := ctx.Err(); err != nil {
			return Candidate{}, false, err
		}
		if useDist {
			if dist < 0.05 || dist > 25.0 {
				return Candidate{}, false, nil
			}
		} else if q < 1 || q > 100 {
			return Candidate{}, false, nil
		}
		if totalAttempts >= opts.MaxAttempts {
			return Candidate{}, false, nil
		}

		distKey := int(math.Round(dist * 10000))
		key := candidateKey{sub: sub, quality: q, distKey: distKey, useDist: useDist}
		if attempted[key] {
			c, ok := evaluated[key]
			return c, ok, nil
		}
		attempted[key] = true
		totalAttempts++

		var outPath string
		var encOpts codec.EncodeOptions
		if useDist {
			outPath = filepath.Join(workDir, fmt.Sprintf("cand_%s_d%05d.jpg", sub, distKey))
			encOpts = codec.EncodeOptions{
				Distance:         dist,
				Subsampling:      sub,
				ProgressiveLevel: opts.ProgressiveLevel,
			}
		} else {
			outPath = filepath.Join(workDir, fmt.Sprintf("cand_%s_q%03d.jpg", sub, q))
			encOpts = codec.EncodeOptions{
				Quality:          q,
				Subsampling:      sub,
				ProgressiveLevel: opts.ProgressiveLevel,
			}
		}

		if err := encoder.Encode(ctx, referencePath, outPath, encOpts); err != nil {
			if ctx.Err() != nil {
				return Candidate{}, false, ctx.Err()
			}
			warnings = append(warnings, fmt.Sprintf("encode failed (%s q=%d d=%.3f): %v", sub, q, dist, err))
			return Candidate{}, false, nil
		}

		info, err := os.Stat(outPath)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("stat failed (%s): %v", outPath, err))
			return Candidate{}, false, nil
		}

		score, err := evaluator.Evaluate(ctx, referencePath, outPath)
		if err != nil {
			if ctx.Err() != nil {
				return Candidate{}, false, ctx.Err()
			}
			warnings = append(warnings, fmt.Sprintf("evaluate failed (%s q=%d d=%.3f): %v", sub, q, dist, err))
			return Candidate{}, false, nil
		}
		if math.IsNaN(score) || math.IsInf(score, 0) {
			warnings = append(warnings, fmt.Sprintf("non-finite score (%s q=%d d=%.3f): %v", sub, q, dist, score))
			return Candidate{}, false, nil
		}

		var bDist float64
		if butteraugli != nil {
			bd, berr := butteraugli.Evaluate(ctx, referencePath, outPath)
			if berr != nil {
				if ctx.Err() != nil {
					return Candidate{}, false, ctx.Err()
				}
				warnings = append(warnings, fmt.Sprintf("butteraugli failed (%s d=%.3f): %v", sub, dist, berr))
			} else if !math.IsNaN(bd) && !math.IsInf(bd, 0) {
				bDist = bd
			}
		}

		cand := Candidate{
			Path:                outPath,
			Quality:             q,
			Distance:            dist,
			Subsampling:         sub,
			ProgressiveLevel:    opts.ProgressiveLevel,
			SizeBytes:           info.Size(),
			Score:               score,
			ButteraugliDistance: bDist,
		}
		evaluated[key] = cand
		recordCandidate(cand)

		if progress != nil {
			bestScore := 0.0
			bestBytes := int64(0)
			if bestMeeting != nil {
				bestScore = bestMeeting.Score
				bestBytes = bestMeeting.SizeBytes
			} else if bestOverall != nil {
				bestScore = bestOverall.Score
				bestBytes = bestOverall.SizeBytes
			}
			progress(Progress{
				Stage:        "optimizing",
				Attempt:      totalAttempts,
				MaxAttempts:  opts.MaxAttempts,
				CurrentScore: score,
				BestScore:    bestScore,
				BestBytes:    bestBytes,
				Fraction:     float64(totalAttempts) / float64(opts.MaxAttempts),
			})
		}

		return cand, true, nil
	}

	searchDistanceMode := func(sub codec.Subsampling, modeLimit int) error {
		startAttempts := totalAttempts
		canTry := func() bool {
			return totalAttempts < opts.MaxAttempts && (totalAttempts-startAttempts) < modeLimit
		}

		// Lower distance = higher quality. Search [0.10, 3.00].
		lo, hi := 0.10, 3.00
		if c, ok, err := tryEncode(sub, 0, 0.80, true); err != nil {
			return err
		} else if ok {
			if c.Score >= opts.TargetScore {
				lo = 0.80 // can try higher distance (smaller file)
			} else {
				hi = 0.80 // need lower distance (higher quality)
			}
		}

		for canTry() && (hi-lo) >= 0.01 {
			mid := math.Round(((lo+hi)/2)*1000) / 1000
			c, ok, err := tryEncode(sub, 0, mid, true)
			if err != nil {
				return err
			}
			if !ok {
				hi = mid
				continue
			}
			if c.Score >= opts.TargetScore {
				lo = mid
			} else {
				hi = mid
			}
		}
		return nil
	}

	searchQualityMode := func(sub codec.Subsampling, modeLimit int) error {
		startAttempts := totalAttempts
		canTry := func() bool {
			return totalAttempts < opts.MaxAttempts && (totalAttempts-startAttempts) < modeLimit
		}

		lo, hi := 1, 100
		pivot := -1

		if canTry() {
			c, ok, err := tryEncode(sub, 90, 0, false)
			if err != nil {
				return err
			}
			if ok {
				if c.Score >= opts.TargetScore {
					hi = 89
					pivot = 90
				} else {
					lo = 91
				}
			}
		}

		if canTry() && lo > 90 {
			c, ok, err := tryEncode(sub, 100, 0, false)
			if err != nil {
				return err
			}
			if ok && c.Score >= opts.TargetScore {
				hi = 99
				pivot = 100
			}
		}

		for canTry() && lo <= hi {
			mid := (lo + hi) / 2
			if attempted[candidateKey{sub: sub, quality: mid}] {
				break
			}
			c, ok, err := tryEncode(sub, mid, 0, false)
			if err != nil {
				return err
			}
			if !ok {
				lo = mid + 1
				continue
			}
			if c.Score >= opts.TargetScore {
				pivot = mid
				hi = mid - 1
			} else {
				lo = mid + 1
			}
		}

		if pivot < 0 {
			for _, q := range []int{95, 85, 98, 92, 99} {
				if !canTry() {
					break
				}
				if _, _, err := tryEncode(sub, q, 0, false); err != nil {
					return err
				}
			}
			return nil
		}

		for _, off := range []int{-1, 1, -2, 2, -3, 3, -4, 4} {
			if !canTry() {
				break
			}
			q := pivot + off
			if q < 1 || q > 100 {
				continue
			}
			if _, _, err := tryEncode(sub, q, 0, false); err != nil {
				return err
			}
		}
		return nil
	}

	runMode := searchQualityMode
	if opts.UseDistance {
		runMode = searchDistanceMode
	}

	if opts.Prefer444 {
		// Prioritize 4:4:4 with full budget; only fall back to 4:2:0 if 4:4:4 couldn't meet target.
		if err := runMode(codec.Subsampling444, opts.MaxAttempts); err != nil {
			return SearchResult{}, err
		}
		if bestMeeting == nil && totalAttempts < opts.MaxAttempts {
			if err := runMode(codec.Subsampling420, opts.MaxAttempts-totalAttempts); err != nil {
				return SearchResult{}, err
			}
		}
	} else {
		firstBudget := opts.MaxAttempts / 2
		if firstBudget < 1 {
			firstBudget = 1
		}
		if err := runMode(codec.Subsampling444, firstBudget); err != nil {
			return SearchResult{}, err
		}
		if err := runMode(codec.Subsampling420, opts.MaxAttempts-totalAttempts); err != nil {
			return SearchResult{}, err
		}
	}

	if bestMeeting != nil {
		return SearchResult{
			Best:      *bestMeeting,
			TargetMet: true,
			Attempts:  totalAttempts,
			Warnings:  warnings,
		}, nil
	}
	if bestOverall != nil {
		warnings = append(warnings, fmt.Sprintf("target SSIMULACRA2 %.2f not met; best score was %.2f (%s q=%d d=%.3f)",
			opts.TargetScore, bestOverall.Score, bestOverall.Subsampling, bestOverall.Quality, bestOverall.Distance))
		return SearchResult{
			Best:      *bestOverall,
			TargetMet: false,
			Attempts:  totalAttempts,
			Warnings:  warnings,
		}, nil
	}

	return SearchResult{}, fmt.Errorf("no valid JPEG candidate could be produced after %d attempts", totalAttempts)
}

func isBetterMeeting(a, b Candidate, prefer444 bool) bool {
	if prefer444 && a.Subsampling != b.Subsampling {
		return a.Subsampling == codec.Subsampling444
	}
	if a.SizeBytes != b.SizeBytes {
		return a.SizeBytes < b.SizeBytes
	}
	if a.ButteraugliDistance > 0 && b.ButteraugliDistance > 0 && math.Abs(a.ButteraugliDistance-b.ButteraugliDistance) > 0.01 {
		return a.ButteraugliDistance < b.ButteraugliDistance
	}
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	if a.Subsampling != b.Subsampling {
		return a.Subsampling == codec.Subsampling444
	}
	return a.Quality < b.Quality
}

func isBetterOverall(a, b Candidate, prefer444 bool) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	if prefer444 && a.Subsampling != b.Subsampling {
		return a.Subsampling == codec.Subsampling444
	}
	if a.SizeBytes != b.SizeBytes {
		return a.SizeBytes < b.SizeBytes
	}
	if a.Subsampling != b.Subsampling {
		return a.Subsampling == codec.Subsampling444
	}
	return a.Quality < b.Quality
}
