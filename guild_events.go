package fluxer

import (
	jsonv2 "encoding/json/v2"
	"fmt"
)

func guildEvent(name string, handle func(*Client, []byte)) Event[*Guild] {
	ev := define[*Guild](name, CacheGuilds|CacheChannels|CacheRoles|CacheMembers|CacheVoiceStates, nil)
	ev.info.handle = handle
	ev.info.wake = func(c *Client, data []byte) {
		if g, ok := c.readGuild(ev.info, data); ok {
			for _, w := range c.events.waiting(ev.info.id) {
				call(c, ev.info, w.(func(*Guild)), g)
			}
		}
	}
	return ev
}

// The guild data is partly under "properties", partly next to it.
func (c *Client) readGuild(info *eventInfo, data []byte) (*Guild, bool) {
	g := &Guild{}
	var props []byte
	members(data, func(name, v []byte) {
		if string(name) == "properties" {
			props = v
		}
	})
	err := jsonv2.Unmarshal(data, g, c.REST.DecodeOptions())
	if err == nil && props != nil {
		err = jsonv2.Unmarshal(props, &g.GuildResponse, c.REST.DecodeOptions())
	}
	if err != nil {
		c.emit(eventError, fmt.Errorf("fluxer: read %s: %w", info.name, err))
		return nil, false
	}
	g.bind(c)
	return g, true
}

func (c *Client) loadGuild(data []byte) {
	if c.cache.what == CacheNone && !c.tracksUsers() && !c.tracksEmojis() && !c.tracksStickers() {
		return
	}
	if g, ok := c.readGuild(Events.GuildCreate.info, c.needed(data)); ok {
		c.cache.load(g)
		c.observe(g)
		c.expressions.learn(c, g)
	}
}

// Nobody is listening during startup: what the cache does not keep is not even decoded.
func (c *Client) needed(data []byte) []byte {
	out := make([]byte, 1, len(data))
	out[0] = '{'
	ok := members(data, func(name, v []byte) {
		keep := true
		switch string(name) {
		case "channels", "threads":
			keep = c.cache.has(CacheChannels)
		case "roles":
			keep = c.cache.has(CacheRoles)
		case "members":
			keep = c.cache.has(CacheMembers) || c.tracksUsers()
		case "voice_states":
			keep = c.cache.has(CacheVoiceStates)
		case "emojis":
			keep = c.tracksEmojis()
		case "stickers":
			keep = c.tracksStickers()
		case "stage_instances", "presences":
			keep = false
		}
		if keep {
			if len(out) > 1 {
				out = append(out, ',')
			}
			out = append(append(append(append(out, '"'), name...), '"', ':'), v...)
		}
	})
	if !ok {
		return data // readGuild reports the error
	}
	return append(out, '}')
}

// Only runs after startup: a join or the end of an outage.
func decodeGuildCreate(c *Client, data []byte) {
	g, ok := c.readGuild(Events.GuildCreate.info, data)
	if !ok {
		return
	}
	c.cache.load(g)
	c.observe(g)
	c.expressions.learn(c, g)
	if c.outage(g.ID, false) {
		c.emit(Events.GuildAvailable, g)
		return
	}
	c.emit(Events.GuildCreate, g)
}

func decodeGuildUpdate(c *Client, data []byte) {
	if g, ok := c.readGuild(Events.GuildUpdate.info, data); ok {
		c.cache.updateGuild(g)
		c.emit(Events.GuildUpdate, g)
	}
}

// Like discord.js, tells "bot was removed" apart from "guild is unavailable".
func decodeGuildDelete(c *Client, data []byte) {
	var v struct {
		ID          Snowflake `json:"id"`
		Unavailable bool      `json:"unavailable"`
	}
	if err := jsonv2.Unmarshal(data, &v); err != nil {
		c.emit(eventError, fmt.Errorf("fluxer: read GUILD_DELETE: %w", err))
		return
	}
	var g *Guild
	if v.Unavailable {
		c.outage(v.ID, true)
		g, _ = c.cache.guild(v.ID)
	} else {
		c.outage(v.ID, false)
		g = c.cache.removeGuild(v.ID)
		c.expressions.forget(v.ID)
	}
	if g == nil {
		g = &Guild{client: c}
		g.ID = v.ID
	}
	if v.Unavailable {
		c.emit(Events.GuildUnavailable, g)
		return
	}
	c.emit(Events.GuildDelete, g)
}

// Result: was id unavailable until now?
func (c *Client) outage(id Snowflake, down bool) (was bool) {
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	was = c.down[id]
	if !down {
		delete(c.down, id)
		return was
	}
	if c.down == nil {
		c.down = make(map[Snowflake]bool)
	}
	c.down[id] = true
	return was
}

func decodeGuildSync(c *Client, data []byte) {
	if g, ok := c.readGuild(Events.GuildSync.info, data); ok {
		c.cache.load(g)
		c.observe(g)
		c.expressions.learn(c, g)
		c.emit(Events.GuildSync, g)
	}
}
