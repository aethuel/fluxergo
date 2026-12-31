package voice

import (
	"encoding/json/v2"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/logging"
	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"

	fluxer "github.com/aethuel/fluxergo"
)

// Calls without a voice server: everybody has a connection to everybody else, and Fluxer only passes on the signals
// they need to find each other. The signals are the same as in Fluxer's own client, so both understand each other.

// Only tests change these.
var (
	setupTime   = 15 * time.Second // to reach somebody, as long as Fluxer's client tries
	restartTime = 10 * time.Second // to find another way after the connection broke
	silentTime  = 5 * time.Second  // a connection gets this long to come back by itself
	knockTime   = 200 * time.Millisecond
	tuneICE     = func(*webrtc.SettingEngine) {}
)

const maxSignal = 16000 // bytes; the gateway hangs up on much more

// line is one of the media lines every connection has, always in this order, used or not.
type line int

const (
	lineMic line = iota
	lineCamera
	lineScreen
	lineScreenSound
	lineCount
)

var lineNames = [lineCount]string{"microphone", "camera", "screen_share", "screen_share_audio"}

func (l line) isVideo() bool { return l == lineCamera || l == lineScreen }

func trackID(connection string, l line) string { return "TR_" + connection + "_" + lineNames[l] }

// signal is everything participants tell each other. Attempt counts the tries to connect, Version the changes of a list.
type signal struct {
	Type    string                   `json:"t"`
	Attempt int64                    `json:"g"`
	SDP     string                   `json:"sdp"`
	ICE     *webrtc.ICECandidateInit `json:"c"`
	Restart bool                     `json:"restart"`
	Version int64                    `json:"v"`
	Tracks  []sharedTrack            `json:"tracks"`
	Wanted  []string                 `json:"sids"`
}

// sharedTrack announces something that can be heard or seen.
type sharedTrack struct {
	Line   string  `json:"src"`
	ID     string  `json:"sid"`
	Muted  bool    `json:"m"`
	Width  float64 `json:"w,omitzero"`
	Height float64 `json:"h,omitzero"`
}

// The same signals as they are sent, each with only its own fields.
type (
	sendSDP struct {
		Type    string `json:"t"` // offer or answer
		Attempt int64  `json:"g"`
		SDP     string `json:"sdp"`
	}
	sendICE struct {
		Type      string                   `json:"t"`
		Attempt   int64                    `json:"g"`
		Candidate *webrtc.ICECandidateInit `json:"c"` // nil after the last one
	}
	sendNeed struct {
		Type    string `json:"t"`
		Attempt int64  `json:"g"`
		Restart bool   `json:"restart,omitzero"`
	}
	sendTracks struct {
		Type    string        `json:"t"`
		Version int64         `json:"v"`
		Tracks  []sharedTrack `json:"tracks"`
	}
	sendWant struct {
		Type    string   `json:"t"`
		Version int64    `json:"v"`
		Wanted  []string `json:"sids"`
	}
)

// mesh is a direct call seen from one participant. All of it happens in one queue, so nothing in it needs a lock.
type mesh struct {
	queue
	conn    string // our own connection
	channel fluxer.Snowflake
	api     *webrtc.API
	config  webrtc.Configuration
	send    func(to string, data fluxer.RawJSON) error
	hears   func(fluxer.Snowflake, line) bool                          // whether anybody listens to what a user sends on this line
	arrives func(p *peer, l line, t *webrtc.TrackRemote, whole func()) // whole asks for a whole picture
	lost    func()                                                     // nobody can be reached directly

	peers   map[string]*peer // by connection
	gone    map[string]bool  // connections that left; late signals must not bring them back
	idle    [lineCount]*webrtc.TrackLocalStaticSample
	shared  [lineCount]atomic.Pointer[shared]
	version int64 // of what we share
	muted   bool
	given   bool // lost was called
	closed  bool

	mu      sync.Mutex
	changed chan struct{} // closed when somebody was reached or given up
}

// shared is something we send at the moment.
type shared struct {
	line          line
	track         *webrtc.TrackLocalStaticSample
	width, height int
	wanted        chan struct{} // somebody needs a whole picture
	heard         chan struct{} // closed once it reaches somebody
	refused       int           // so many cannot play the format
}

// queue runs jobs one after another. It needs no goroutine while there is nothing to do.
type queue struct {
	qmu    sync.Mutex
	jobs   []func()
	busy   bool
	failed func(panicked any) // without it, a panic in a job ends the program
}

func (q *queue) do(job func()) {
	q.qmu.Lock()
	defer q.qmu.Unlock()
	q.jobs = append(q.jobs, job)
	if !q.busy {
		q.busy = true
		go q.run()
	}
}

func (q *queue) run() {
	for {
		q.qmu.Lock()
		if len(q.jobs) == 0 {
			q.jobs, q.busy = nil, false
			q.qmu.Unlock()
			return
		}
		job := q.jobs[0]
		q.jobs = q.jobs[1:]
		q.qmu.Unlock()
		q.try(job)
	}
}

func (q *queue) try(job func()) {
	defer func() {
		if q.failed == nil {
			return
		}
		if r := recover(); r != nil {
			q.failed(r)
		}
	}()
	job()
}

// wait runs a job and returns when it is done. Never call it from within a job.
func (q *queue) wait(job func()) {
	done := make(chan struct{})
	q.do(func() { defer close(done); job() })
	<-done
}

var videoFeedback = []webrtc.RTCPFeedback{{Type: "goog-remb"}, {Type: "ccm", Parameter: "fir"}, {Type: "nack"}, {Type: "nack", Parameter: "pli"}}

const h264Format = "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id="

// capabilityOf is how a format is announced.
func capabilityOf(mime string) webrtc.RTPCodecCapability {
	c := webrtc.RTPCodecCapability{MimeType: mime, ClockRate: 90000}
	switch mime {
	case webrtc.MimeTypeOpus:
		c.ClockRate, c.Channels = 48000, 2
	case webrtc.MimeTypeH264:
		c.SDPFmtpLine = h264Format + "42e01f"
	}
	return c
}

func directAPI() (*webrtc.API, error) {
	media := &webrtc.MediaEngine{}
	opus := capabilityOf(webrtc.MimeTypeOpus)
	opus.SDPFmtpLine = "minptime=10;useinbandfec=1"
	if err := media.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: opus, PayloadType: 111}, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, err
	}
	// Few formats and no extra stream for repeats, because the description has to fit into one signal.
	for _, f := range []struct {
		mime, format string
		id           webrtc.PayloadType
	}{
		{webrtc.MimeTypeH264, h264Format + "42e01f", 102}, {webrtc.MimeTypeH264, h264Format + "42001f", 104}, {webrtc.MimeTypeH264, h264Format + "4d001f", 106},
		{webrtc.MimeTypeH264, h264Format + "64001f", 112}, {webrtc.MimeTypeVP8, "", 96}, {webrtc.MimeTypeVP9, "profile-id=0", 98}, {webrtc.MimeTypeAV1, "", 45}, {webrtc.MimeTypeH265, "", 116},
	} {
		c := webrtc.RTPCodecCapability{MimeType: f.mime, ClockRate: 90000, SDPFmtpLine: f.format, RTCPFeedback: videoFeedback}
		if err := media.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: c, PayloadType: f.id}, webrtc.RTPCodecTypeVideo); err != nil {
			return nil, err
		}
	}
	extras := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(media, extras); err != nil {
		return nil, err
	}
	settings := webrtc.SettingEngine{LoggerFactory: silence{}}
	tuneICE(&settings)
	return webrtc.NewAPI(webrtc.WithMediaEngine(media), webrtc.WithInterceptorRegistry(extras), webrtc.WithSettingEngine(settings)), nil
}

func newMesh(conn string, channel fluxer.Snowflake, ice []webrtc.ICEServer, muted bool) (*mesh, error) {
	api, err := directAPI()
	if err != nil {
		return nil, err
	}
	m := &mesh{
		conn: conn, channel: channel, api: api, muted: muted, config: webrtc.Configuration{ICEServers: ice, BundlePolicy: webrtc.BundlePolicyMaxBundle},
		peers: map[string]*peer{}, gone: map[string]bool{}, version: time.Now().UnixMilli(), changed: make(chan struct{}),
	}
	for l := range lineCount { // a line always carries something, otherwise it could not be used later
		mime := webrtc.MimeTypeOpus
		if l.isVideo() {
			mime = webrtc.MimeTypeH264
		}
		if m.idle[l], err = webrtc.NewTrackLocalStaticSample(capabilityOf(mime), lineNames[l], "fluxergo"); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// see follows who joins and leaves.
func (m *mesh) see(v *fluxer.VoiceState) {
	m.do(func() {
		if m.closed || v.ConnectionID == "" || v.ConnectionID == m.conn {
			return
		}
		p := m.peers[v.ConnectionID]
		switch here := v.ChannelID == m.channel; {
		case here && v.P2P && p == nil:
			delete(m.gone, v.ConnectionID)
			m.meet(v.ConnectionID, v.ID).start()
		case !here:
			m.gone[v.ConnectionID] = true
			if p != nil {
				delete(m.peers, p.id)
				p.shut()
				m.tell()
			}
		}
	})
}

// hear takes a signal. The gateway only passes on those of people in the same call, so whoever sends one is there.
func (m *mesh) hear(v *fluxer.VoiceSignal) {
	var s signal
	if err := json.Unmarshal(v.Data, &s); err != nil {
		return
	}
	m.do(func() {
		if m.closed || v.From == m.conn || m.gone[v.From] {
			return
		}
		p := m.peers[v.From]
		if p == nil {
			p = m.meet(v.From, v.UserID)
			p.take(&s)
			p.start()
		} else if p.user == v.UserID {
			p.take(&s)
		}
	})
}

func (m *mesh) meet(id string, user fluxer.Snowflake) *peer {
	p := &peer{m: m, id: id, user: user, offers: m.conn < id}
	m.peers[id] = p
	return p
}

// resume repeats what may have been lost while the gateway was away.
func (m *mesh) resume() {
	m.do(func() {
		for _, p := range m.peers {
			switch {
			case p.state == unreachable:
				continue
			case p.state == connected:
				if p.healing {
					p.heal()
				}
			case p.offers:
				p.offer()
			default:
				p.calm()
				p.need()
			}
			p.introduce()
		}
	})
}

func (m *mesh) close() {
	m.do(func() {
		m.closed = true
		for id, p := range m.peers {
			delete(m.peers, id)
			p.shut()
		}
		m.tell()
	})
}

// tell wakes everybody who waits for a change.
func (m *mesh) tell() {
	m.mu.Lock()
	defer m.mu.Unlock()
	close(m.changed)
	m.changed = make(chan struct{})
}

// status counts the others. changed is closed as soon as it is not true any more.
func (m *mesh) status() (up, open, out int, changed <-chan struct{}) {
	m.mu.Lock()
	changed = m.changed
	m.mu.Unlock()
	m.wait(func() {
		for _, p := range m.peers {
			switch p.state {
			case connected:
				up++
			case trying:
				open++
			case unreachable:
				out++
			}
		}
	})
	return up, open, out, changed
}

// users are the people who can be heard.
func (m *mesh) users() (out []fluxer.Snowflake) {
	m.wait(func() {
		for _, p := range m.peers {
			if p.state == connected && !slices.Contains(out, p.user) {
				out = append(out, p.user)
			}
		}
	})
	return out
}

// rethink tells everybody what we want to have of them by now.
func (m *mesh) rethink() {
	m.do(func() {
		for _, p := range m.peers {
			p.ask()
		}
	})
}

// --- What we send ---

func (m *mesh) share(s *shared) {
	m.wait(func() {
		m.shared[s.line].Store(s)
		m.announce()
	})
}

func (m *mesh) unshare(s *shared) {
	m.wait(func() {
		if m.shared[s.line].CompareAndSwap(s, nil) {
			m.announce()
		}
	})
}

func (m *mesh) mute(muted bool) {
	m.do(func() {
		if m.muted != muted {
			m.muted = muted
			m.announce()
		}
	})
}

func (m *mesh) announce() {
	m.version++
	for _, p := range m.peers {
		p.signal(m.list())
		p.sync()
	}
}

func (m *mesh) list() sendTracks {
	out := sendTracks{Type: "tracks", Version: m.version, Tracks: []sharedTrack{}}
	for l := range lineCount {
		if s := m.shared[l].Load(); s != nil {
			out.Tracks = append(out.Tracks, sharedTrack{lineNames[l], trackID(m.conn, l), l == lineMic && m.muted, float64(s.width), float64(s.height)})
		}
	}
	return out
}

// reaches is called when somebody new gets it.
func (s *shared) reaches() {
	select {
	case <-s.heard:
	default:
		close(s.heard)
	}
	s.need()
}

func (s *shared) need() {
	select {
	case s.wanted <- struct{}{}:
	default:
	}
}

// listen waits for somebody who needs a whole picture. It ends with the connection.
func (m *mesh) listen(s *webrtc.RTPSender, l line) {
	for {
		packets, _, err := s.ReadRTCP()
		if err != nil {
			return
		}
		if slices.ContainsFunc(packets, func(p rtcp.Packet) bool {
			switch p.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
				return true
			}
			return false
		}) {
			m.do(func() {
				if x := m.shared[l].Load(); x != nil {
					x.need()
				}
			})
		}
	}
}

// silence keeps the WebRTC library from writing to stderr.
type silence struct{}

func (silence) NewLogger(string) logging.LeveledLogger { return silence{} }
func (silence) Trace(string)                           {}
func (silence) Tracef(string, ...any)                  {}
func (silence) Debug(string)                           {}
func (silence) Debugf(string, ...any)                  {}
func (silence) Info(string)                            {}
func (silence) Infof(string, ...any)                   {}
func (silence) Warn(string)                            {}
func (silence) Warnf(string, ...any)                   {}
func (silence) Error(string)                           {}
func (silence) Errorf(string, ...any)                  {}
