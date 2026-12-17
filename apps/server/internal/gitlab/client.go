package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client 调 GitLab REST API v4；token 为管理员或某个用户的个人访问令牌。
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

func New(baseURL, token string) *Client {
	return &Client{baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"), token: strings.TrimSpace(token), http: &http.Client{Timeout: 30 * time.Second}}
}

func (c *Client) Enabled() bool { return c != nil && c.baseURL != "" && c.token != "" }

func (c *Client) BaseURL() string { return c.baseURL }

// WithToken 同一 GitLab、换成另一个令牌（用户身份）。
func (c *Client) WithToken(token string) *Client {
	return &Client{baseURL: c.baseURL, token: strings.TrimSpace(token), http: c.http}
}

// Error GitLab 返回的非 2xx 响应。
type Error struct {
	Status int
	Body   string
}

func (e *Error) Error() string { return fmt.Sprintf("gitlab %d: %s", e.Status, e.Body) }

// IsStatus err 是否为指定状态码的 GitLab 响应。
func IsStatus(err error, status int) bool {
	ge, ok := err.(*Error)
	return ok && ge.Status == status
}

// Do 发一个 JSON 请求；path 以 /api/v4/ 开头。out 为 nil 时丢弃响应体。
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	resp, err := c.Raw(ctx, method, path, reader, "application/json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &Error{Status: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	if out == nil || len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, out)
}

// Raw 发原始请求并返回响应（调用方关闭 Body）；用于把用户请求原样转给 GitLab。
func (c *Client) Raw(ctx context.Context, method, path string, body io.Reader, contentType string) (*http.Response, error) {
	if !c.Enabled() {
		return nil, fmt.Errorf("gitlab is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)
	if body != nil && contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return c.http.Do(req)
}

// User GitLab 用户。
type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// Group GitLab 群组。
type Group struct {
	ID       int64  `json:"id"`
	FullPath string `json:"full_path"`
}

// Project GitLab 仓库。
type Project struct {
	ID                int64    `json:"id"`
	Path              string   `json:"path"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	AvatarURL         string   `json:"avatar_url"`
	PathWithNamespace string   `json:"path_with_namespace"`
	HTTPURLToRepo     string   `json:"http_url_to_repo"`
	Topics            []string `json:"topics"`
	Archived          bool     `json:"archived"`
}

func (c *Client) FindUser(ctx context.Context, username string) (User, bool, error) {
	var users []User
	if err := c.Do(ctx, http.MethodGet, "/api/v4/users?username="+url.QueryEscape(username), nil, &users); err != nil {
		return User{}, false, err
	}
	for _, u := range users {
		if strings.EqualFold(u.Username, username) {
			return u, true, nil
		}
	}
	return User{}, false, nil
}

func (c *Client) CreateUser(ctx context.Context, username, name, email, password string) (User, error) {
	var u User
	err := c.Do(ctx, http.MethodPost, "/api/v4/users", map[string]any{
		"username": username, "name": name, "email": email, "password": password, "skip_confirmation": true,
	}, &u)
	return u, err
}

// CreateUserToken 管理员为用户签发个人访问令牌。
func (c *Client) CreateUserToken(ctx context.Context, userID int64, name string, scopes []string, expires time.Time) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	err := c.Do(ctx, http.MethodPost, fmt.Sprintf("/api/v4/users/%d/personal_access_tokens", userID), map[string]any{
		"name": name, "scopes": scopes, "expires_at": expires.Format("2006-01-02"),
	}, &out)
	return out.Token, err
}

func (c *Client) GetGroup(ctx context.Context, path string) (Group, error) {
	var g Group
	err := c.Do(ctx, http.MethodGet, "/api/v4/groups/"+url.PathEscape(path), nil, &g)
	return g, err
}

// GetProject 按 id 或 <群组>/<路径> 读仓库。
func (c *Client) GetProject(ctx context.Context, project string) (Project, error) {
	var p Project
	err := c.Do(ctx, http.MethodGet, "/api/v4/projects/"+url.PathEscape(project), nil, &p)
	return p, err
}

// CreateProject 在群组里建空仓库。
func (c *Client) CreateProject(ctx context.Context, namespaceID int64, path, name string) (Project, error) {
	var p Project
	err := c.Do(ctx, http.MethodPost, "/api/v4/projects", map[string]any{
		"name": name, "path": path, "namespace_id": namespaceID,
	}, &p)
	return p, err
}

// CreateFile 在 branch 上新建文件；空仓库时这就是第一笔提交，分支随之出现。
func (c *Client) CreateFile(ctx context.Context, project, branch, filePath, content, message string) error {
	return c.Do(ctx, http.MethodPost, "/api/v4/projects/"+url.PathEscape(project)+"/repository/files/"+url.PathEscape(filePath), map[string]any{
		"branch": branch, "content": content, "commit_message": message,
	}, nil)
}

// UpdateFile 改 branch 上已有文件。
func (c *Client) UpdateFile(ctx context.Context, project, branch, filePath, content, message string) error {
	return c.Do(ctx, http.MethodPut, "/api/v4/projects/"+url.PathEscape(project)+"/repository/files/"+url.PathEscape(filePath), map[string]any{
		"branch": branch, "content": content, "commit_message": message,
	}, nil)
}

// WriteFile 在 branch 上写入文件：没有就新建，已有就改。
func (c *Client) WriteFile(ctx context.Context, project, branch, filePath, content, message string) error {
	err := c.CreateFile(ctx, project, branch, filePath, content, message)
	if IsStatus(err, http.StatusBadRequest) || IsStatus(err, http.StatusConflict) {
		return c.UpdateFile(ctx, project, branch, filePath, content, message)
	}
	return err
}

// EnsureProjectMember 把用户加入仓库；已是成员时把权限改成 accessLevel。
func (c *Client) EnsureProjectMember(ctx context.Context, project string, userID int64, accessLevel int) error {
	base := "/api/v4/projects/" + url.PathEscape(project) + "/members"
	err := c.Do(ctx, http.MethodPost, base, map[string]any{
		"user_id": userID, "access_level": accessLevel,
	}, nil)
	if IsStatus(err, http.StatusConflict) {
		return c.Do(ctx, http.MethodPut, fmt.Sprintf("%s/%d", base, userID), map[string]any{
			"access_level": accessLevel,
		}, nil)
	}
	return err
}

// EnsureGroupMember 把用户加入群组；已是成员时把权限改成 accessLevel。
func (c *Client) EnsureGroupMember(ctx context.Context, groupID, userID int64, accessLevel int) error {
	err := c.Do(ctx, http.MethodPost, fmt.Sprintf("/api/v4/groups/%d/members", groupID), map[string]any{
		"user_id": userID, "access_level": accessLevel,
	}, nil)
	if IsStatus(err, http.StatusConflict) {
		return c.Do(ctx, http.MethodPut, fmt.Sprintf("/api/v4/groups/%d/members/%d", groupID, userID), map[string]any{
			"access_level": accessLevel,
		}, nil)
	}
	return err
}

// GroupProjects 群组下未归档的仓库；topic 非空时只取带该标签的。
func (c *Client) GroupProjects(ctx context.Context, groupPath, topic string) ([]Project, error) {
	var out []Project
	for page := 1; ; page++ {
		var rows []Project
		q := fmt.Sprintf("/api/v4/groups/%s/projects?archived=false&per_page=100&page=%d", url.PathEscape(groupPath), page)
		if topic != "" {
			q += "&topic=" + url.QueryEscape(topic)
		}
		if err := c.Do(ctx, http.MethodGet, q, nil, &rows); err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if len(rows) < 100 {
			return out, nil
		}
	}
}

// BranchCommit 仓库某分支最新提交的 SHA；project 为 id 或 <群组>/<路径>。
func (c *Client) BranchCommit(ctx context.Context, project, branch string) (string, error) {
	var out struct {
		Commit struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	err := c.Do(ctx, http.MethodGet, "/api/v4/projects/"+url.PathEscape(project)+"/repository/branches/"+url.PathEscape(branch), nil, &out)
	if err == nil && out.Commit.ID == "" {
		err = fmt.Errorf("分支 %s 没有提交", branch)
	}
	return out.Commit.ID, err
}

// TreeFiles 仓库在 ref 上的全部文件路径（递归，不含目录）。
func (c *Client) TreeFiles(ctx context.Context, project, ref string) ([]string, error) {
	var out []string
	for page := 1; ; page++ {
		var rows []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		}
		q := fmt.Sprintf("/api/v4/projects/%s/repository/tree?ref=%s&recursive=true&per_page=100&page=%d",
			url.PathEscape(project), url.QueryEscape(ref), page)
		if err := c.Do(ctx, http.MethodGet, q, nil, &rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.Type == "blob" {
				out = append(out, r.Path)
			}
		}
		if len(rows) < 100 {
			return out, nil
		}
	}
}

// RawFile 仓库在 ref 上某个文件的内容。
func (c *Client) RawFile(ctx context.Context, project, ref, path string, limit int64) ([]byte, error) {
	resp, err := c.Raw(ctx, http.MethodGet, "/api/v4/projects/"+url.PathEscape(project)+"/repository/files/"+url.PathEscape(path)+"/raw?ref="+url.QueryEscape(ref), nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &Error{Status: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s 超过 %d 字节", path, limit)
	}
	return b, nil
}

// CurrentUser 当前令牌对应用户。
func (c *Client) CurrentUser(ctx context.Context) (User, error) {
	var u User
	err := c.Do(ctx, http.MethodGet, "/api/v4/user", nil, &u)
	return u, err
}

// GroupMemberAccess 用户在群组里的 access_level；非成员时 ok=false。
func (c *Client) GroupMemberAccess(ctx context.Context, groupPath string, userID int64) (level int, ok bool, err error) {
	var m struct {
		AccessLevel int `json:"access_level"`
	}
	err = c.Do(ctx, http.MethodGet, fmt.Sprintf("/api/v4/groups/%s/members/all/%d", url.PathEscape(groupPath), userID), nil, &m)
	if IsStatus(err, http.StatusNotFound) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return m.AccessLevel, true, nil
}

// MergeRequest 群组合并请求摘要。
type MergeRequest struct {
	IID          int64  `json:"iid"`
	ProjectID    int64  `json:"project_id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	WebURL       string `json:"web_url"`
	CreatedAt    string `json:"created_at"`
	MergeStatus  string `json:"merge_status"`
	HasConflicts bool   `json:"has_conflicts"`
	Author       struct {
		Username string `json:"username"`
		Name     string `json:"name"`
	} `json:"author"`
	References struct {
		Full string `json:"full"`
	} `json:"references"`
}

// MRPage 合并请求一页。
type MRPage struct {
	Items      []MergeRequest
	Page       int
	NextPage   int
	Total      int
	TotalPages int
}

// GroupMergeRequests 群组打开的合并请求（新的在前）。
func (c *Client) GroupMergeRequests(ctx context.Context, groupPath, search string, page, perPage int) (MRPage, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 50
	}
	q := fmt.Sprintf("/api/v4/groups/%s/merge_requests?state=opened&scope=all&order_by=created_at&sort=desc&per_page=%d&page=%d",
		url.PathEscape(groupPath), perPage, page)
	if strings.TrimSpace(search) != "" {
		q += "&search=" + url.QueryEscape(strings.TrimSpace(search))
	}
	var items []MergeRequest
	headers, err := c.DoHeaders(ctx, http.MethodGet, q, nil, &items)
	if err != nil {
		return MRPage{}, err
	}
	return MRPage{
		Items:      items,
		Page:       page,
		NextPage:   atoiHeader(headers.Get("X-Next-Page")),
		Total:      atoiHeader(headers.Get("X-Total")),
		TotalPages: atoiHeader(headers.Get("X-Total-Pages")),
	}, nil
}

func atoiHeader(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// MergeMR 合并指定仓库的合并请求。
func (c *Client) MergeMR(ctx context.Context, projectID, iid int64) (MergeRequest, error) {
	var out MergeRequest
	err := c.Do(ctx, http.MethodPut, fmt.Sprintf("/api/v4/projects/%d/merge_requests/%d/merge", projectID, iid), map[string]any{
		"should_remove_source_branch": true,
	}, &out)
	return out, err
}

// CloseMR 关闭指定仓库的合并请求。
func (c *Client) CloseMR(ctx context.Context, projectID, iid int64) (MergeRequest, error) {
	var out MergeRequest
	err := c.Do(ctx, http.MethodPut, fmt.Sprintf("/api/v4/projects/%d/merge_requests/%d", projectID, iid), map[string]any{
		"state_event": "close",
	}, &out)
	return out, err
}

// ArchiveProject 归档仓库（下架）；project 为 id 或 path_with_namespace。
func (c *Client) ArchiveProject(ctx context.Context, project string) (Project, error) {
	var p Project
	err := c.Do(ctx, http.MethodPost, "/api/v4/projects/"+url.PathEscape(project)+"/archive", nil, &p)
	return p, err
}

// DoHeaders 同 Do，并返回响应头（分页用）。
func (c *Client) DoHeaders(ctx context.Context, method, path string, body, out any) (http.Header, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	resp, err := c.Raw(ctx, method, path, reader, "application/json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.Header, &Error{Status: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	if out != nil && len(b) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			return resp.Header, err
		}
	}
	return resp.Header, nil
}
