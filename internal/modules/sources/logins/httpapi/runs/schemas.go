package runs

type Response struct {
	TaskID string `json:"task_id"`
	Queue  string `json:"queue"`
}
