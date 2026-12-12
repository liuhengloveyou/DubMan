package playback

// ClockCorrection describes how a follower should catch up with a master clock.
type ClockCorrection struct {
	Seek   bool
	SeekNS int64
	Rate   float64
}

// FollowClock calculates a gentle rate correction for a follower, or requests
// a hard seek when the clocks differ beyond driftNS. Positive drift means the
// master is ahead, so the follower must run faster.
func FollowClock(masterNS, followerNS, driftNS int64) ClockCorrection {
	if driftNS < 0 { driftNS = 0 }
	diff := masterNS - followerNS
	absDiff := diff
	if absDiff < 0 { absDiff = -absDiff }
	if absDiff > driftNS {
		return ClockCorrection{Seek: true, SeekNS: masterNS, Rate: 1}
	}
	rate := 1.0
	if absDiff >= 5_000_000 {
		rate += float64(diff) / 5_000_000_000
		if rate < 0.98 { rate = 0.98 }
		if rate > 1.02 { rate = 1.02 }
	}
	return ClockCorrection{Rate: rate}
}
