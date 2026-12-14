package moodle

import (
	"context"
	"fmt"
	"net/url"
)

// Limits on how much of each listing is fetched in one call.
const (
	DiscussionLimit   = 100 // discussions per forum
	ConversationLimit = 100 // conversations per user
	MessageLimit      = 200 // newest messages per conversation
)

// Forum is a course forum; Type "news" marks the course announcements.
type Forum struct {
	ID       int64  `json:"id"`
	CourseID int64  `json:"course"`
	Type     string `json:"type"`
	Name     string `json:"name"`
}

// Discussion is a forum discussion together with its opening post.
type Discussion struct {
	Discussion   int64  `json:"discussion"` // discussion id (Post.DiscussionID)
	Subject      string `json:"subject"`
	Message      string `json:"message"` // HTML
	Author       string `json:"userfullname"`
	Created      int64  `json:"created"`
	TimeModified int64  `json:"timemodified"`
	NumReplies   int    `json:"numreplies"`
}

// Post is one post of a discussion.
type Post struct {
	ID          int64  `json:"id"`
	ParentID    int64  `json:"parentid"`
	Subject     string `json:"subject"`
	Message     string `json:"message"` // HTML
	TimeCreated int64  `json:"timecreated"`
	Author      struct {
		FullName string `json:"fullname"`
	} `json:"author"`
}

// GradeItem is one row of a course's user grade report.
type GradeItem struct {
	ItemName   string `json:"itemname"`
	ItemType   string `json:"itemtype"` // "course" for the course total
	Grade      string `json:"gradeformatted"`
	Range      string `json:"rangeformatted"`
	Percentage string `json:"percentageformatted"`
	Feedback   string `json:"feedback"` // HTML
	GradedAt   int64  `json:"gradedategraded"`
}

// Member is a participant of a conversation.
type Member struct {
	ID       int64  `json:"id"`
	FullName string `json:"fullname"`
}

// Message is one private message.
type Message struct {
	ID          int64  `json:"id"`
	UserFrom    int64  `json:"useridfrom"`
	Text        string `json:"text"` // HTML
	TimeCreated int64  `json:"timecreated"`
}

// Conversation is a private (or group) message conversation. Messages holds
// only the latest message when it comes from Conversations.
type Conversation struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	Members  []Member  `json:"members"`
	Messages []Message `json:"messages"`
}

// Forums lists the forums of a course.
func (c *Client) Forums(ctx context.Context, courseID int64) ([]Forum, error) {
	var out []Forum
	err := c.call(ctx, "mod_forum_get_forums_by_courses",
		url.Values{"courseids[0]": {fmt.Sprint(courseID)}}, &out)
	return out, err
}

// ForumDiscussions lists the newest discussions of a forum.
func (c *Client) ForumDiscussions(ctx context.Context, forumID int64) ([]Discussion, error) {
	var out struct {
		Discussions []Discussion `json:"discussions"`
	}
	err := c.call(ctx, "mod_forum_get_forum_discussions", url.Values{
		"forumid": {fmt.Sprint(forumID)},
		"page":    {"0"},
		"perpage": {fmt.Sprint(DiscussionLimit)},
	}, &out)
	return out.Discussions, err
}

// DiscussionPosts returns every post of a discussion.
func (c *Client) DiscussionPosts(ctx context.Context, discussionID int64) ([]Post, error) {
	var out struct {
		Posts []Post `json:"posts"`
	}
	err := c.call(ctx, "mod_forum_get_discussion_posts",
		url.Values{"discussionid": {fmt.Sprint(discussionID)}}, &out)
	return out.Posts, err
}

// GradeItems returns the user's grade report rows for a course.
func (c *Client) GradeItems(ctx context.Context, courseID, userID int64) ([]GradeItem, error) {
	var out struct {
		UserGrades []struct {
			GradeItems []GradeItem `json:"gradeitems"`
		} `json:"usergrades"`
	}
	err := c.call(ctx, "gradereport_user_get_grade_items", url.Values{
		"courseid": {fmt.Sprint(courseID)},
		"userid":   {fmt.Sprint(userID)},
	}, &out)
	var items []GradeItem
	for _, ug := range out.UserGrades {
		items = append(items, ug.GradeItems...)
	}
	return items, err
}

// Conversations lists the user's conversations.
func (c *Client) Conversations(ctx context.Context, userID int64) ([]Conversation, error) {
	var out struct {
		Conversations []Conversation `json:"conversations"`
	}
	err := c.call(ctx, "core_message_get_conversations", url.Values{
		"userid":    {fmt.Sprint(userID)},
		"limitfrom": {"0"},
		"limitnum":  {fmt.Sprint(ConversationLimit)},
	}, &out)
	return out.Conversations, err
}

// ConversationMessages returns the newest messages of a conversation and its members.
func (c *Client) ConversationMessages(ctx context.Context, userID, convID int64) ([]Member, []Message, error) {
	var out struct {
		Members  []Member  `json:"members"`
		Messages []Message `json:"messages"`
	}
	err := c.call(ctx, "core_message_get_conversation_messages", url.Values{
		"currentuserid": {fmt.Sprint(userID)},
		"convid":        {fmt.Sprint(convID)},
		"limitfrom":     {"0"},
		"limitnum":      {fmt.Sprint(MessageLimit)},
		"newest":        {"1"},
	}, &out)
	return out.Members, out.Messages, err
}
