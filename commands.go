package gobale

import (
	"errors"
	"fmt"
	"regexp"
)

var cmdNameRe = regexp.MustCompile(`^[a-zA-Z0-9_]{2,32}$`)

// CommandsChain manages the bot command menu
type CommandsChain struct {
	b    *Bot
	list []BotCommand
}

// Commands opens the command menu chain
func (b *Bot) Commands() *CommandsChain { return &CommandsChain{b: b} }

// Add appends a command (name without slash)
func (c *CommandsChain) Add(command, description string) *CommandsChain {
	c.list = append(c.list, BotCommand{Command: command, Description: description})
	return c
}

// FromRoutes appends every command documented with .Desc()
func (c *CommandsChain) FromRoutes() *CommandsChain {
	c.list = append(c.list, c.b.commandList()...)
	return c
}

// Go validates and publishes the list, replacing the current menu
func (c *CommandsChain) Go() (bool, error) {
	if len(c.list) == 0 {
		return false, errors.New("gobale: no commands to publish")
	}
	for _, cmd := range c.list {
		if !cmdNameRe.MatchString(cmd.Command) {
			return false, fmt.Errorf("gobale: invalid command name %q (2-32 latin letters, digits or _)", cmd.Command)
		}
		if n := len([]rune(cmd.Description)); n < 1 || n > 256 {
			return false, fmt.Errorf("gobale: command %q description must be 1-256 characters", cmd.Command)
		}
	}
	return newCall[bool](c.b, "setMyCommands").Param("commands", c.list).Go()
}

// Get returns the current menu
func (c *CommandsChain) Get() ([]BotCommand, error) {
	return newCall[[]BotCommand](c.b, "getMyCommands").Go()
}

// Clear deletes the menu
func (c *CommandsChain) Clear() (bool, error) { return newCall[bool](c.b, "deleteMyCommands").Go() }

// AskReview asks a user to rate the bot after a delay; Bale may skip showing the form
func (b *Bot) AskReview(userID int64, delaySeconds int) *Call[bool] {
	return newCall[bool](b, "askReview").Param("user_id", userID).Param("delay_seconds", delaySeconds)
}

// AskReview asks the current user to rate the bot, best called right after a successful service
func (c *Ctx) AskReview(delaySeconds int) *Call[bool] {
	return c.Bot.AskReview(c.UserID(), delaySeconds).Context(c.ctx)
}

// TopicsChain manages topics inside a private chat with the bot
type TopicsChain struct {
	b    *Bot
	chat any
}

// Topics opens the topic management chain of a private chat
func (b *Bot) Topics(chat any) *TopicsChain { return &TopicsChain{b: b, chat: chat} }

// Topics opens the topic chain of the current chat
func (c *Ctx) Topics() *TopicsChain { return c.Bot.Topics(c.ChatID()) }

// Create makes a topic (1-64 characters)
func (t *TopicsChain) Create(name string) *Call[*ForumTopic] {
	return newCall[*ForumTopic](t.b, "createForumTopic").Param("chat_id", t.chat).Param("name", name)
}

// Rename changes a topic name
func (t *TopicsChain) Rename(threadID int64, name string) *Call[bool] {
	return newCall[bool](t.b, "editForumTopic").Param("chat_id", t.chat).Param("message_thread_id", threadID).Param("name", name)
}

// Delete removes a topic
func (t *TopicsChain) Delete(threadID int64) *Call[bool] {
	return newCall[bool](t.b, "deleteForumTopic").Param("chat_id", t.chat).Param("message_thread_id", threadID)
}
