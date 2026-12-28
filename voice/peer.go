package voice

import (
	"encoding/json/v2"
	"slices"
	"sync"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	fluxer "github.com/aethuel/fluxergo"
)

type peerState int

const (
	trying peerState = iota
	connected
	unreachable
)

// peer is one other participant.
type peer struct {
	m      *mesh
	id     string // their connection
	user   fluxer.Snowflake
	offers bool // of two, the one with the smaller connection ID makes the offer

	state    peerState
	attempt  int64
	epoch    int // makes old timers harmless
	pc       *webrtc.PeerConnection
	lines    [lineCount]*webrtc.RTPTransceiver
	sending  [lineCount]*webrtc.TrackLocalStaticSample
	numbers  [lineCount]*numbers
	early    []webrtc.ICECandidateInit // arrived before the description they belong to
	answered bool
	healing  bool // looking for another way

	theirs    int64 // version of what they share
	offered   []sharedTrack
	wanted    []string // of ours
	wantedAt  int64
	asked     []string // of theirs
	askedAt   int64
	timers    []*time.Timer
	isWaiting bool // for the connection to come back by itself
}

// sync gives every line of a peer what they want to have of it.
func (p *peer) sync() {
	if p.pc == nil {
		return
	}
	for l := range lineCount {
		s := p.m.shared[l].Load()
		want := p.m.idle[l]
		if s != nil && slices.Contains(p.wanted, trackID(p.m.conn, l)) {
			want = s.track
		}
		if p.sending[l] != want {
			err := p.lines[l].Sender().ReplaceTrack(onward{want, p.numbers[l]})
			if err == nil {
				p.sending[l] = want
			} else if s != nil && want == s.track { // they cannot play it
				s.refused++
				p.sending[l] = want // do not try again
				p.m.tell()
			}
		}
		if s != nil && p.sending[l] == s.track && p.state == connected {
			s.reaches()
		}
	}
}

func (p *peer) signal(data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	if len(raw) > maxSignal-256 { // the rest is for the addresses around it
		p.fail()
		return
	}
	_ = p.m.send(p.id, raw) // without a gateway it is lost, resume repeats what matters
}

// introduce says what we share and what we want of theirs.
func (p *peer) introduce() {
	p.signal(p.m.list())
	if p.askedAt > 0 {
		p.signal(sendWant{"want", p.askedAt, p.asked})
	}
}

func (p *peer) start() {
	if p.pc != nil || p.state == unreachable {
		return
	}
	if p.offers {
		p.offer()
		return
	}
	if p.attempt == 0 {
		p.need()
	}
}

func (p *peer) need() {
	p.limit(setupTime, p.fail)
	p.signal(sendNeed{Type: "need-offer"})
	p.knock(knockTime)
}

// knock repeats what nobody answers, because the gateway drops everything that comes before both are in the call.
func (p *peer) knock(after time.Duration) {
	p.limit(after, func() {
		if p.state != trying || p.answered {
			return
		}
		if !p.offers {
			p.signal(sendNeed{Type: "need-offer"})
		} else if p.pc != nil && p.pc.LocalDescription() != nil {
			p.introduce()
			p.signal(sendSDP{"offer", p.attempt, p.pc.LocalDescription().SDP}) // by now with our addresses
		}
		p.knock(2 * after)
	})
}

func (p *peer) take(s *signal) {
	if p.state == unreachable || s.Attempt < 0 || s.Version < 0 {
		return
	}
	switch s.Type {
	case "tracks":
		p.learn(s)
	case "want":
		if s.Version > p.wantedAt {
			p.wantedAt, p.wanted = s.Version, s.Wanted
			p.sync()
		}
	case "need-offer":
		switch {
		case !p.offers || s.Attempt == p.attempt && p.answered && !s.Restart:
		case !s.Restart:
			p.offer()
		case s.Attempt == p.attempt:
			p.heal()
		}
	case "offer":
		if p.offers || s.Attempt < p.attempt || s.Attempt > p.attempt && !p.open(s.Attempt) || p.pc == nil {
			return
		}
		p.describe(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: s.SDP})
		p.answer()
	case "answer":
		if p.offers && p.pc != nil && s.Attempt == p.attempt && p.pc.SignalingState() == webrtc.SignalingStateHaveLocalOffer {
			p.describe(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: s.SDP})
			p.answered = true
		}
	case "ice":
		if p.pc == nil || s.Attempt != p.attempt {
			return
		}
		c := webrtc.ICECandidateInit{} // empty: that was the last one
		if s.ICE != nil {
			c = *s.ICE
		}
		if p.pc.RemoteDescription() == nil {
			if len(p.early) < maxWaiting {
				p.early = append(p.early, c)
			}
			return
		}
		_ = p.pc.AddICECandidate(c) // one bad address of many does no harm
	}
}

func (p *peer) learn(s *signal) {
	if s.Version <= p.theirs {
		return
	}
	for i, t := range s.Tracks {
		l := slices.Index(lineNames[:], t.Line)
		if l < 0 || t.ID != trackID(p.id, line(l)) || slices.ContainsFunc(s.Tracks[:i], func(o sharedTrack) bool { return o.Line == t.Line }) {
			return
		}
	}
	p.theirs, p.offered = s.Version, s.Tracks
	p.ask()
}

// ask wants what somebody here listens to, and nothing else.
func (p *peer) ask() {
	if p.theirs == 0 {
		return
	}
	want := []string{}
	for _, t := range p.offered {
		if p.m.hears(p.user, line(slices.Index(lineNames[:], t.Line))) {
			want = append(want, t.ID)
		}
	}
	slices.Sort(want)
	if !slices.Equal(want, p.asked) {
		p.asked, p.askedAt = want, max(p.askedAt+1, time.Now().UnixMilli())
		p.signal(sendWant{"want", p.askedAt, want})
	}
}

// open prepares a fresh connection with its four lines.
func (p *peer) open(attempt int64) bool {
	p.shut()
	p.attempt, p.state = attempt, trying
	p.limit(setupTime, p.fail)
	pc, err := p.m.api.NewPeerConnection(p.m.config)
	if err != nil {
		p.fail()
		return false
	}
	p.pc = pc
	for l := range lineCount {
		p.numbers[l] = &numbers{}
		t, err := pc.AddTransceiverFromTrack(onward{p.m.idle[l], p.numbers[l]}, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendrecv})
		if err != nil {
			p.fail()
			return false
		}
		p.lines[l], p.sending[l] = t, p.m.idle[l]
		go p.m.listen(t.Sender(), l)
	}
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		var init *webrtc.ICECandidateInit
		if c != nil {
			init = new(c.ToJSON())
		}
		p.with(pc, func() { p.signal(sendICE{"ice", p.attempt, init}) })
	})
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) { p.with(pc, func() { p.moved(s) }) })
	pc.OnTrack(func(t *webrtc.TrackRemote, r *webrtc.RTPReceiver) {
		p.with(pc, func() {
			for l, x := range p.lines {
				if x.Receiver() == r {
					go p.m.arrives(p, line(l), t, func() {
						_ = pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(t.SSRC())}})
					})
				}
			}
		})
	})
	p.introduce()
	p.sync()
	return true
}

// with runs a job unless there is another connection by now.
func (p *peer) with(pc *webrtc.PeerConnection, job func()) {
	p.m.do(func() {
		if p.pc == pc && !p.m.closed {
			job()
		}
	})
}

func (p *peer) offer() {
	next := p.attempt + 1
	if p.attempt == 0 {
		next = time.Now().UnixMilli()
	}
	if p.open(next) {
		p.propose(nil)
		p.knock(knockTime)
	}
}

func (p *peer) propose(opts *webrtc.OfferOptions) {
	d, err := p.pc.CreateOffer(opts)
	if err == nil {
		err = p.pc.SetLocalDescription(d)
	}
	if err != nil {
		p.fail()
		return
	}
	p.signal(sendSDP{"offer", p.attempt, d.SDP})
}

func (p *peer) answer() {
	if p.pc == nil {
		return
	}
	d, err := p.pc.CreateAnswer(nil)
	if err == nil {
		err = p.pc.SetLocalDescription(d)
	}
	if err != nil {
		p.fail()
		return
	}
	p.signal(sendSDP{"answer", p.attempt, d.SDP})
}

func (p *peer) describe(d webrtc.SessionDescription) {
	if err := p.pc.SetRemoteDescription(d); err != nil {
		p.fail()
		return
	}
	for _, c := range p.early {
		_ = p.pc.AddICECandidate(c)
	}
	p.early = nil
}

func (p *peer) moved(s webrtc.PeerConnectionState) {
	switch s {
	case webrtc.PeerConnectionStateConnected:
		p.calm()
		p.state, p.healing, p.isWaiting = connected, false, false
		p.sync()
		p.m.tell()
	case webrtc.PeerConnectionStateDisconnected:
		if !p.isWaiting && !p.healing {
			p.isWaiting = true
			p.limit(silentTime, p.heal)
		}
	case webrtc.PeerConnectionStateFailed:
		if p.healing {
			p.fail()
		} else {
			p.heal()
		}
	}
}

// heal looks for another way to the peer over the same connection.
func (p *peer) heal() {
	if p.pc == nil {
		return
	}
	first := !p.healing
	if p.healing, p.isWaiting = true, false; first {
		p.calm()
		p.limit(restartTime, func() {
			if p.healing = false; p.pc.ConnectionState() != webrtc.PeerConnectionStateConnected {
				p.fail()
			}
		})
	}
	switch d := p.pc.LocalDescription(); {
	case !p.offers:
		p.signal(sendNeed{"need-offer", p.attempt, true})
	case first:
		p.propose(&webrtc.OfferOptions{ICERestart: true})
	case p.pc.SignalingState() == webrtc.SignalingStateHaveLocalOffer && d != nil: // the first one was lost
		p.signal(sendSDP{"offer", p.attempt, d.SDP})
	}
}

func (p *peer) fail() {
	if p.state == unreachable {
		return
	}
	p.shut()
	p.state = unreachable
	p.m.tell()
	for _, o := range p.m.peers {
		if o.state != unreachable {
			return
		}
	}
	if !p.m.given && !p.m.closed {
		p.m.given = true
		p.m.lost()
	}
}

// limit runs a job unless calm or shut come first.
func (p *peer) limit(d time.Duration, job func()) {
	epoch := p.epoch
	p.timers = append(p.timers, time.AfterFunc(d, func() {
		p.m.do(func() {
			if p.epoch == epoch && !p.m.closed {
				job()
			}
		})
	}))
}

func (p *peer) calm() {
	p.epoch++
	for _, t := range p.timers {
		t.Stop()
	}
	p.timers = nil
}

func (p *peer) shut() {
	p.calm()
	if p.pc != nil {
		go func(pc *webrtc.PeerConnection) { _ = pc.Close() }(p.pc)
	}
	p.pc, p.early, p.answered, p.healing, p.isWaiting = nil, nil, false, false, false
	p.lines, p.sending = [lineCount]*webrtc.RTPTransceiver{}, [lineCount]*webrtc.TrackLocalStaticSample{}
}

// onward lets something new on a line go on with the numbers of what was there before. Each track would start with
// random ones, and receivers throw away everything that looks older than what they already have.
type onward struct {
	*webrtc.TrackLocalStaticSample
	line *numbers
}

// numbers are the last ones on a line to one peer.
type numbers struct {
	mu        sync.Mutex
	at        time.Time // zero as long as nothing was sent
	sequence  uint16
	timestamp uint32
}

type onwardContext struct {
	webrtc.TrackLocalContext
	out *onwardWriter
}

func (c onwardContext) WriteStream() webrtc.TrackLocalWriter { return c.out }

func (o onward) Bind(ctx webrtc.TrackLocalContext) (webrtc.RTPCodecParameters, error) {
	return o.TrackLocalStaticSample.Bind(onwardContext{ctx, &onwardWriter{TrackLocalWriter: ctx.WriteStream(), line: o.line, rate: o.Codec().ClockRate}})
}

type onwardWriter struct {
	webrtc.TrackLocalWriter
	line      *numbers
	rate      uint32 // of the clock, per second
	started   bool
	sequence  uint16 // to add
	timestamp uint32
}

func (w *onwardWriter) WriteRTP(h *rtp.Header, payload []byte) (int, error) {
	l, now, own := w.line, time.Now(), *h // the header also goes to the others
	l.mu.Lock()
	if !l.at.IsZero() {
		clock := l.timestamp + uint32(now.Sub(l.at).Seconds()*float64(w.rate))
		if !w.started {
			w.sequence, w.timestamp = l.sequence+1-h.SequenceNumber, clock-h.Timestamp
		} else if behind := int32(clock - h.Timestamp - w.timestamp); behind > int32(w.rate/5) { // the clock went on during a pause
			w.timestamp += uint32(behind)
		}
	}
	w.started = true
	own.SequenceNumber += w.sequence
	own.Timestamp += w.timestamp
	l.at, l.sequence, l.timestamp = now, own.SequenceNumber, own.Timestamp
	l.mu.Unlock()
	return w.TrackLocalWriter.WriteRTP(&own, payload)
}
