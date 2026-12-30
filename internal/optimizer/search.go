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
		if butteraugli != nil && opts.MaxButteraugli > 0 {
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
			denom := opts.MaxAttempts
			if useDist && denom > 5 {
				denom = 5 // smart initial distance typically converges in ~3-5 attempts
			}
			frac := float64(totalAttempts) / float64(denom)
			if frac > 0.98 {
				frac = 0.98
			}
			progress(Progress{
				Stage:        "optimizing",
				Attempt:      totalAttempts,
				MaxAttempts:  denom,
				CurrentScore: score,
				BestScore:    bestScore,
				BestBytes:    bestBytes,
				Fraction:     frac,
			})
		}

		return cand, true, nil
	}

	searchDistanceMode := func(sub codec.Subsampling, modeLimit int) error {
		startAttempts := totalAttempts
		canTry := func() bool {
			return totalAttempts < opts.MaxAttempts && (totalAttempts-startAttempts) < modeLimit
		}

		// Secant / linear interpolation search matching jpegmini-helper.
		sweetHi := opts.TargetScore + 0.35
		aim := opts.TargetScore + 0.08
		dLo, sLo, hasLo := 0.10, -1e9, false // passing side (score >= target)
		dHi, sHi, hasHi := 3.00, 1e9, false  // failing side (score < target)

		updateBounds := func(d, s float64) {
			if s >= opts.TargetScore {
				if !hasLo || d > dLo {
					dLo, sLo, hasLo = d, s, true
				}
			} else {
				if !hasHi || d < dHi {
					dHi, sHi, hasHi = d, s, true
				}
			}
		}

		prevD := initialDistanceGuess(opts.TargetScore)
		prevS := 0.0
		havePrev := false
		if canTry() {
			if c, ok, err := tryEncode(sub, 0, prevD, true); err != nil {
				return err
			} else if ok {
				prevS = c.Score
				havePrev = true
				updateBounds(prevD, c.Score)
				if c.Score >= opts.TargetScore && c.Score <= sweetHi {
					return nil
				}
			}
		}

		lastD, lastS, haveTwo := prevD, prevS, false
		for step := 0; step < 5 && canTry(); step++ {
			var nextD float64
			if hasLo && hasHi {
				ds := sLo - sHi
				if math.Abs(ds) > 0.05 {
					t := (aim - sHi) / ds
					if t < 0.15 {
						t = 0.15
					} else if t > 0.85 {
						t = 0.85
					}
					nextD = dHi + t*(dLo-dHi)
				} else {
					nextD = 0.5 * (dLo + dHi)
				}
			} else if haveTwo && math.Abs(lastS-prevS) > 0.05 {
				slope := (lastS - prevS) / (lastD - prevD)
				delta := (aim - lastS) / slope
				if delta < -0.45 {
					delta = -0.45
				} else if delta > 0.45 {
					delta = 0.45
				}
				nextD = lastD + delta
			} else if havePrev {
				delta := (aim - prevS) / -10.0
				if delta < -0.35 {
					delta = -0.35
				} else if delta > 0.35 {
					delta = 0.35
				}
				nextD = prevD + delta
			} else {
				nextD = 0.55
			}

			if nextD < 0.10 {
				nextD = 0.10
			} else if nextD > 3.00 {
				nextD = 3.00
			}
			nextD = math.Round(nextD*1000) / 1000
			if hasLo && hasHi && math.Abs(dHi-dLo) < 0.025 {
				break
			}
			if havePrev && math.Abs(nextD-lastD) < 0.008 {
				if lastS >= opts.TargetScore {
					nextD = math.Min(3.00, lastD+0.02)
				} else {
					nextD = math.Max(0.10, lastD-0.02)
				}
			}

			c, ok, err := tryEncode(sub, 0, nextD, true)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			updateBounds(nextD, c.Score)
			prevD, prevS = lastD, lastS
			lastD, lastS = nextD, c.Score
			havePrev = true
			haveTwo = true

			if c.Score >= opts.TargetScore && c.Score <= sweetHi {
				return nil
			}
			if hasLo && hasHi && math.Abs(dHi-dLo) < 0.03 {
				return nil
			}
		}

		if bestMeeting == nil && canTry() {
			_, _, err := tryEncode(sub, 0, 0.15, true)
			if err != nil {
				return err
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

	// Evaluate Butteraugli once on the winning candidate if not already evaluated per attempt.
	evalFinalButteraugli := func(cand *Candidate) {
		if butteraugli == nil || cand == nil || cand.ButteraugliDistance > 0 {
			return
		}
		bd, berr := butteraugli.Evaluate(ctx, referencePath, cand.Path)
		if berr != nil {
			warnings = append(warnings, fmt.Sprintf("butteraugli final eval failed: %v", berr))
			return
		}
		if !math.IsNaN(bd) && !math.IsInf(bd, 0) {
			cand.ButteraugliDistance = bd
		}
	}

	if bestMeeting != nil {
		evalFinalButteraugli(bestMeeting)
		return SearchResult{
			Best:      *bestMeeting,
			TargetMet: true,
			Attempts:  totalAttempts,
			Warnings:  warnings,
		}, nil
	}
	if bestOverall != nil {
		evalFinalButteraugli(bestOverall)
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

// initialDistanceGuess estimates a starting cjpegli --distance from the target SSIMULACRA2 score
// based on our 100-image benchmark curve (e.g. 88 -> ~0.55, 85 -> ~0.90, 90 -> ~0.35).
func initialDistanceGuess(targetScore float64) float64 {
	switch {
	case targetScore >= 92:
		return 0.25
	case targetScore >= 90:
		return 0.35
	case targetScore >= 88:
		return 0.55
	case targetScore >= 86:
		return 0.72
	case targetScore >= 84:
		return 0.95
	case targetScore >= 80:
		return 1.35
	default:
		return 1.80
	}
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
