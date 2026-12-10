package gh

// PullRequest is the display-ready form of a GitHub pull request.
type PullRequest struct {
	Number         int     `json:"number"`
	Title          string  `json:"title"`
	State          string  `json:"state"`
	IsDraft        bool    `json:"isDraft"`
	URL            string  `json:"url"`
	HeadRefName    string  `json:"headRefName"`
	HeadRefOid     string  `json:"headRefOid"`
	BaseRefName    string  `json:"baseRefName"`
	ReviewDecision string  `json:"reviewDecision"`
	Mergeable      string  `json:"mergeable"`
	Author         string  `json:"-"`
	Checks         []Check `json:"-"`
}

// Check is one status check attached to a pull request.
type Check struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url"`
}

// Run is one GitHub Actions workflow run.
type Run struct {
	ID           int64  `json:"databaseId"`
	Name         string `json:"displayTitle"`
	WorkflowName string `json:"workflowName"`
	Event        string `json:"event"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	HeadBranch   string `json:"headBranch"`
	CreatedAt    string `json:"createdAt"`
	URL          string `json:"url"`
	Jobs         []Job  `json:"jobs"`
}

// Job is one job inside a workflow run.
type Job struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	Steps      []Step `json:"steps"`
}

// Step is one step inside a workflow job.
type Step struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

// ReviewComment is one review or discussion comment on a pull request.
type ReviewComment struct {
	Author string `json:"-"`
	Path   string `json:"-"`
	Line   int    `json:"-"`
	Body   string `json:"-"`
	URL    string `json:"-"`
	Kind   string `json:"-"`
}
