package edl

// Pure timeline edit operations. Every helper clones its input, preserves
// take/shot lineage, and validates the resulting six-track EDL. Persistence,
// accepted-take authorization, and concurrency belong to the production service.

import (
	"fmt"
	"math"
	"strings"
)

// CloneTimeline is the function form of Clone for callers holding a snapshot.
func CloneTimeline(t *Timeline) *Timeline { return t.Clone() }

// TrimClip is the function form of Timeline.TrimClip.
func TrimClip(t *Timeline, kind TrackKind, clipID string, sourceIn, sourceOut, duration float64) error {
	return t.TrimClip(kind, clipID, sourceIn, sourceOut, duration)
}

// SplitClip is the function form of Timeline.SplitClip.
func SplitClip(t *Timeline, kind TrackKind, clipID string, at float64, rightID string) error {
	return t.SplitClip(kind, clipID, at, rightID)
}

// DeleteClip is the function form of Timeline.DeleteClip.
func DeleteClip(t *Timeline, kind TrackKind, clipID string) error {
	return t.DeleteClip(kind, clipID)
}

// ReorderClip is the function form of Timeline.ReorderClip.
func ReorderClip(t *Timeline, kind TrackKind, clipID string, index int, preserveGaps bool) error {
	return t.ReorderClip(kind, clipID, index, preserveGaps)
}

// Clone returns a deep copy suitable for an independent edit transaction.
func (t *Timeline) Clone() *Timeline {
	if t == nil {
		return nil
	}
	cp := *t
	cp.Tracks = make([]Track, len(t.Tracks))
	for i, tr := range t.Tracks {
		cp.Tracks[i] = tr
		cp.Tracks[i].Clips = make([]Clip, len(tr.Clips))
		for j, cl := range tr.Clips {
			cp.Tracks[i].Clips[j] = cl
			cp.Tracks[i].Clips[j].LineageRefs = append([]string(nil), cl.LineageRefs...)
		}
		cp.Tracks[i].Cues = make([]Cue, len(tr.Cues))
		for j, cue := range tr.Cues {
			cp.Tracks[i].Cues[j] = cue
			cp.Tracks[i].Cues[j].LineageRefs = append([]string(nil), cue.LineageRefs...)
		}
	}
	return &cp
}

// TrimClip changes source and/or timeline bounds without changing clip identity.
// A source trim shortens the placed duration by default. An explicit positive
// duration permits a retime, while still requiring the source range to exist.
func (t *Timeline) TrimClip(kind TrackKind, clipID string, sourceIn, sourceOut, duration float64) error {
	next := t.Clone()
	cl, err := next.clip(kind, clipID)
	if err != nil {
		return err
	}
	oldSourceIn, oldSourceOut, oldDuration := cl.SourceInSec, cl.SourceOutSec, cl.DurationSec
	oldSourceStart := cl.TimelineStartSec + (sourceIn-oldSourceIn)*(oldDuration/(oldSourceOut-oldSourceIn))
	cl.SourceInSec, cl.SourceOutSec = sourceIn, sourceOut
	if duration > 0 {
		cl.DurationSec = duration
	} else {
		cl.DurationSec = oldDuration - (sourceIn - oldSourceIn) - (oldSourceOut - sourceOut)
	}
	if cl.DurationSec <= 0 {
		cl.DurationSec = sourceOut - sourceIn
	}
	cl.TimelineStartSec = oldSourceStart
	if kind == TrackVideo {
		next.removeUncoveredLinkedItems()
	}
	return next.commit(t)
}

// SplitClip splits at an episode-clock position. Both halves retain the
// original take/shot lineage and proportionally divided fades.
func (t *Timeline) SplitClip(kind TrackKind, clipID string, timelineSec float64, rightClipID string) error {
	next := t.Clone()
	tr := next.Track(kind)
	if tr == nil || kind == TrackSubtitle {
		return fmt.Errorf("track %q cannot split clips", kind)
	}
	for i := range tr.Clips {
		cl := tr.Clips[i]
		if cl.ClipID != clipID {
			continue
		}
		if timelineSec <= cl.TimelineStartSec || timelineSec >= cl.TimelineStartSec+cl.DurationSec {
			return fmt.Errorf("split position %.3f is outside clip %s", timelineSec, clipID)
		}
		if strings.TrimSpace(rightClipID) == "" {
			rightClipID = clipID + "_split"
		}
		leftDuration := timelineSec - cl.TimelineStartSec
		rightDuration := cl.DurationSec - leftDuration
		sourceSplit := cl.SourceInSec + (cl.SourceOutSec-cl.SourceInSec)*(leftDuration/cl.DurationSec)
		right := cl
		right.ClipID = rightClipID
		right.SourceInSec = sourceSplit
		right.TimelineStartSec = timelineSec
		right.DurationSec = rightDuration
		right.FadeInSec = 0
		tr.Clips[i].SourceOutSec = sourceSplit
		tr.Clips[i].DurationSec = leftDuration
		tr.Clips[i].FadeOutSec = 0
		tr.Clips = append(tr.Clips, Clip{})
		copy(tr.Clips[i+2:], tr.Clips[i+1:])
		tr.Clips[i+1] = right
		if kind == TrackVideo {
			next.removeUncoveredLinkedItems()
		}
		return next.commit(t)
	}
	return fmt.Errorf("%s clip %s not found", kind, clipID)
}

// DeleteClip removes one clip. Video deletion leaves a real timeline gap and
// removes linked post-dubbed dialogue/voiceover/subtitles in that source range.
// Unrelated music and ambience stay on the episode clock.
func (t *Timeline) DeleteClip(kind TrackKind, clipID string) error {
	next := t.Clone()
	tr := next.Track(kind)
	if tr == nil || kind == TrackSubtitle {
		return fmt.Errorf("track %q cannot delete clips", kind)
	}
	for i := range tr.Clips {
		if tr.Clips[i].ClipID != clipID {
			continue
		}
		removed := tr.Clips[i]
		tr.Clips = append(tr.Clips[:i], tr.Clips[i+1:]...)
		if kind == TrackVideo {
			next.exciseLinkedRange(removed)
			next.removeUncoveredLinkedItems()
		}
		return next.commit(t)
	}
	return fmt.Errorf("%s clip %s not found", kind, clipID)
}

// ReorderClip moves a clip within one track. By default the track is packed
// from zero; preserveGaps instead keeps the old positions of the other clips.
// Reordering is an EDL-only operation and never alters upstream shot locks.
func (t *Timeline) ReorderClip(kind TrackKind, clipID string, newIndex int, preserveGaps bool) error {
	next := t.Clone()
	tr := next.Track(kind)
	if tr == nil || kind == TrackSubtitle {
		return fmt.Errorf("track %q cannot reorder clips", kind)
	}
	if newIndex < 0 || newIndex >= len(tr.Clips) {
		return fmt.Errorf("clip index %d out of range", newIndex)
	}
	oldIndex := -1
	for i := range tr.Clips {
		if tr.Clips[i].ClipID == clipID {
			oldIndex = i
			break
		}
	}
	if oldIndex < 0 {
		return fmt.Errorf("%s clip %s not found", kind, clipID)
	}
	oldStarts := map[string]float64{}
	for _, old := range t.Track(kind).Clips {
		oldStarts[old.ClipID] = old.TimelineStartSec
	}
	cl := tr.Clips[oldIndex]
	tr.Clips = append(tr.Clips[:oldIndex], tr.Clips[oldIndex+1:]...)
	tr.Clips = append(tr.Clips, Clip{})
	copy(tr.Clips[newIndex+1:], tr.Clips[newIndex:])
	tr.Clips[newIndex] = cl
	if !preserveGaps {
		var cursor float64
		for i := range tr.Clips {
			tr.Clips[i].TimelineStartSec = cursor
			cursor += tr.Clips[i].DurationSec
		}
	} else {
		positions := make([]float64, len(t.Track(kind).Clips))
		for i, old := range t.Track(kind).Clips {
			positions[i] = old.TimelineStartSec
		}
		for i := range tr.Clips {
			tr.Clips[i].TimelineStartSec = positions[i]
		}
	}
	sortTrack(tr)
	if kind == TrackVideo {
		next.shiftLinkedRange(oldStarts)
		next.removeUncoveredLinkedItems()
	}
	return next.commit(t)
}

// MoveClip sets an audio clip's episode-clock position without altering source.
func (t *Timeline) MoveClip(kind TrackKind, clipID string, timelineStart float64) error {
	if kind == TrackVideo || kind == TrackSubtitle {
		return fmt.Errorf("MoveClip is for dialogue/voiceover/ambience/music tracks")
	}
	next := t.Clone()
	cl, err := next.clip(kind, clipID)
	if err != nil {
		return err
	}
	cl.TimelineStartSec = timelineStart
	sortTrack(next.Track(kind))
	return next.commit(t)
}

// SetClipAudio updates gain, fades and (for video) native-audio enablement.
// Nil fields remain unchanged. Gain is linear; zero retains legacy default gain.
// Use SetClipMuted for explicit silence.
func (t *Timeline) SetClipAudio(kind TrackKind, clipID string, gain, fadeIn, fadeOut *float64, nativeAudio *bool) error {
	if kind == TrackSubtitle {
		return fmt.Errorf("subtitle track has no clip audio")
	}
	next := t.Clone()
	cl, err := next.clip(kind, clipID)
	if err != nil {
		return err
	}
	if gain != nil {
		cl.Gain = *gain
	}
	if fadeIn != nil {
		cl.FadeInSec = *fadeIn
	}
	if fadeOut != nil {
		cl.FadeOutSec = *fadeOut
	}
	if nativeAudio != nil {
		if kind != TrackVideo {
			return fmt.Errorf("native_audio is only valid on video clips")
		}
		cl.NativeAudio = *nativeAudio
	}
	return next.commit(t)
}

// SetVideoClipPosition moves a take on the episode clock, preserving gaps and
// shifting its linked post-dubbed dialogue and subtitle cues by the same delta.
func (t *Timeline) SetVideoClipPosition(clipID string, timelineStart float64) error {
	next := t.Clone()
	tr := next.Track(TrackVideo)
	if tr == nil {
		return fmt.Errorf("video track not found")
	}
	for i := range tr.Clips {
		cl := &tr.Clips[i]
		if cl.ClipID != clipID {
			continue
		}
		oldStart := cl.TimelineStartSec
		cl.TimelineStartSec = timelineStart
		next.shiftLinkedRange(map[string]float64{clipID: oldStart})
		next.removeUncoveredLinkedItems()
		sortTrack(tr)
		return next.commit(t)
	}
	return fmt.Errorf("video clip %s not found", clipID)
}

// SetClipMuted explicitly silences or restores one media clip. Video silence
// does not remove its picture; NativeAudio independently controls take audio.
func (t *Timeline) SetClipMuted(kind TrackKind, clipID string, muted bool) error {
	if kind == TrackSubtitle {
		return fmt.Errorf("use SetTrackMuted for subtitle visibility")
	}
	next := t.Clone()
	cl, err := next.clip(kind, clipID)
	if err != nil {
		return err
	}
	cl.Muted = muted
	return next.commit(t)
}

// SetTrackMuted enables or disables a complete audio or subtitle track.
func (t *Timeline) SetTrackMuted(kind TrackKind, muted bool) error {
	if kind == TrackVideo {
		return fmt.Errorf("mute video native audio per clip or disable its native_audio")
	}
	next := t.Clone()
	tr := next.Track(kind)
	if tr == nil {
		return fmt.Errorf("track %q not found", kind)
	}
	tr.Muted = muted
	return next.commit(t)
}

// UpsertSubtitle inserts or replaces a cue, then canonically orders the track.
func (t *Timeline) UpsertSubtitle(cue Cue) error {
	next := t.Clone()
	tr := next.Track(TrackSubtitle)
	if tr == nil {
		return fmt.Errorf("subtitle track not found")
	}
	for i := range tr.Cues {
		if tr.Cues[i].CueID == cue.CueID {
			tr.Cues[i] = cue
			sortCues(tr.Cues)
			return next.commit(t)
		}
	}
	tr.Cues = append(tr.Cues, cue)
	sortCues(tr.Cues)
	return next.commit(t)
}

// DeleteSubtitle removes a cue by stable ID.
func (t *Timeline) DeleteSubtitle(cueID string) error {
	next := t.Clone()
	tr := next.Track(TrackSubtitle)
	if tr == nil {
		return fmt.Errorf("subtitle track not found")
	}
	for i := range tr.Cues {
		if tr.Cues[i].CueID == cueID {
			tr.Cues = append(tr.Cues[:i], tr.Cues[i+1:]...)
			return next.commit(t)
		}
	}
	return fmt.Errorf("subtitle cue %s not found", cueID)
}

// CompactVideo removes video gaps while retaining the current clip order.
// Audio and subtitles are intentionally not rippled implicitly.
func (t *Timeline) CompactVideo() error {
	next := t.Clone()
	tr := next.Track(TrackVideo)
	if tr == nil {
		return fmt.Errorf("video track not found")
	}
	var cursor float64
	for i := range tr.Clips {
		tr.Clips[i].TimelineStartSec = cursor
		cursor += tr.Clips[i].DurationSec
	}
	return next.commit(t)
}

func sharesLineage(left, right []string) bool {
	known := map[string]bool{}
	for _, ref := range left {
		known[ref] = true
	}
	for _, ref := range right {
		if known[ref] {
			return true
		}
	}
	return false
}

// shiftLinkedRange moves each linked item exactly once. Video start positions
// must already reflect the edit; their previous positions come from oldStarts.
func (t *Timeline) shiftLinkedRange(oldStarts map[string]float64) {
	video := t.Track(TrackVideo)
	movements := map[string]float64{}
	for _, clip := range video.Clips {
		delta := clip.TimelineStartSec - oldStarts[clip.ClipID]
		if math.Abs(delta) > 1e-6 {
			movements[clip.ClipID] = delta
		}
	}
	for _, kind := range []TrackKind{TrackDialogue, TrackVoiceover} {
		tr := t.Track(kind)
		for i := range tr.Clips {
			clip := &tr.Clips[i]
			for j := range video.Clips {
				segment := video.Clips[j]
				delta, moved := movements[segment.ClipID]
				if moved && linkedToVideo(clip.TakeRef, clip.LineageRefs, segment) {
					clip.TimelineStartSec += delta
					break
				}
			}
		}
		sortTrack(tr)
	}
	for i := range t.Track(TrackSubtitle).Cues {
		cue := &t.Track(TrackSubtitle).Cues[i]
		for j := range video.Clips {
			segment := video.Clips[j]
			delta, moved := movements[segment.ClipID]
			if moved && linkedToVideo(cue.TakeRef, cue.LineageRefs, segment) {
				cue.StartSec += delta
				cue.EndSec += delta
				break
			}
		}
	}
	sortCues(t.Track(TrackSubtitle).Cues)
}

func linkedToVideo(takeRef string, refs []string, video Clip) bool {
	return (takeRef != "" && takeRef == video.TakeRef) || sharesLineage(refs, video.LineageRefs)
}

// removeUncoveredLinkedItems drops dialogue/subtitles that no longer fit
// entirely inside one retained segment of their accepted take. Splitting a
// take creates a real editorial boundary; spanning audio must not leak across
// it after an intervening interval has been cut away.
func (t *Timeline) removeUncoveredLinkedItems() {
	video := t.Track(TrackVideo)
	if video == nil {
		return
	}
	for _, kind := range []TrackKind{TrackDialogue, TrackVoiceover} {
		track := t.Track(kind)
		kept := track.Clips[:0]
		for _, clip := range track.Clips {
			matched, covered := false, false
			for _, segment := range video.Clips {
				if !linkedToVideo(clip.TakeRef, clip.LineageRefs, segment) {
					continue
				}
				matched = true
				if clip.TimelineStartSec >= segment.TimelineStartSec-1e-6 &&
					clip.TimelineStartSec+clip.DurationSec <= segment.TimelineStartSec+segment.DurationSec+1e-6 {
					covered = true
					break
				}
			}
			if covered || !matched {
				kept = append(kept, clip)
			}
		}
		track.Clips = kept
	}
	subtitle := t.Track(TrackSubtitle)
	cues := subtitle.Cues[:0]
	for _, cue := range subtitle.Cues {
		matched, covered := false, false
		for _, segment := range video.Clips {
			if !linkedToVideo(cue.TakeRef, cue.LineageRefs, segment) {
				continue
			}
			matched = true
			if cue.StartSec >= segment.TimelineStartSec-1e-6 && cue.EndSec <= segment.TimelineStartSec+segment.DurationSec+1e-6 {
				covered = true
				break
			}
		}
		if covered || !matched {
			cues = append(cues, cue)
		}
	}
	subtitle.Cues = cues
}

// exciseLinkedRange drops only material linked to the excluded video window.
// The caller may retain a gap; no absolute-time dialogue survives the cut.
func (t *Timeline) exciseLinkedRange(video Clip) {
	start, end := video.TimelineStartSec, video.TimelineStartSec+video.DurationSec
	for _, kind := range []TrackKind{TrackDialogue, TrackVoiceover} {
		tr := t.Track(kind)
		kept := tr.Clips[:0]
		for _, clip := range tr.Clips {
			linked := sharesLineage(clip.LineageRefs, video.LineageRefs)
			if !linked || clip.TimelineStartSec < start || clip.TimelineStartSec+clip.DurationSec > end {
				kept = append(kept, clip)
			}
		}
		tr.Clips = kept
	}
	tr := t.Track(TrackSubtitle)
	cues := tr.Cues[:0]
	for _, cue := range tr.Cues {
		linked := sharesLineage(cue.LineageRefs, video.LineageRefs) || (cue.StartSec >= start && cue.EndSec <= end)
		if !linked || cue.StartSec < start || cue.EndSec > end {
			cues = append(cues, cue)
		}
	}
	tr.Cues = cues
}

// fitLinkedRange removes material outside one retained video window. It
// preserves only complete coverage: dialogue and subtitle cues are never
// silently retimed or left as misleading edge fragments. Music and ambience
// are episode-clock assets and are intentionally not rippled.
func (t *Timeline) fitLinkedRange(video Clip) {
	start, end := video.TimelineStartSec, video.TimelineStartSec+video.DurationSec
	for _, kind := range []TrackKind{TrackDialogue, TrackVoiceover} {
		track := t.Track(kind)
		kept := track.Clips[:0]
		for _, linked := range track.Clips {
			if !linkedToVideo(linked.TakeRef, linked.LineageRefs, video) ||
				(linked.TimelineStartSec >= start-1e-6 && linked.TimelineStartSec+linked.DurationSec <= end+1e-6) {
				kept = append(kept, linked)
			}
		}
		track.Clips = kept
	}
	subtitle := t.Track(TrackSubtitle)
	cues := subtitle.Cues[:0]
	for _, cue := range subtitle.Cues {
		if !linkedToVideo(cue.TakeRef, cue.LineageRefs, video) ||
			(cue.StartSec >= start-1e-6 && cue.EndSec <= end+1e-6) {
			cues = append(cues, cue)
		}
	}
	subtitle.Cues = cues
}

func (t *Timeline) clip(kind TrackKind, clipID string) (*Clip, error) {
	tr := t.Track(kind)
	if tr == nil || kind == TrackSubtitle {
		return nil, fmt.Errorf("track %q not found or has no clips", kind)
	}
	for i := range tr.Clips {
		if tr.Clips[i].ClipID == clipID {
			return &tr.Clips[i], nil
		}
	}
	return nil, fmt.Errorf("%s clip %s not found", kind, clipID)
}

func (t *Timeline) commit(dst *Timeline) error {
	if err := t.Validate(); err != nil {
		return err
	}
	*dst = *t
	return nil
}

func sortTrack(tr *Track) {
	sortClips(tr.Clips)
}

func sortCues(cues []Cue) {
	for i := 1; i < len(cues); i++ {
		for j := i; j > 0 && cues[j].StartSec < cues[j-1].StartSec; j-- {
			cues[j], cues[j-1] = cues[j-1], cues[j]
		}
	}
}
