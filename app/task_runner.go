package app

import (
	"context"
	"fmt"

	"DubMan/internal/engine"
	"DubMan/internal/jobs"
)

// 所有模型调用统一经 jobs.Queue（方案 §15.2）。
// 这里集中定义优先级与合并键，避免各调用点自行决定调度语义。

func taskKey(projectID, kind string, id int) string {
	return fmt.Sprintf("%s:%s:%d", projectID, kind, id)
}

func (a *app) synthesizeTask(ctx context.Context, req engine.Synthesis, key string, priority jobs.Priority) ([]byte, error) {
	if a.jobs == nil || a.engine == nil {
		if a.engine == nil {
			return nil, fmt.Errorf("引擎未初始化")
		}
		return a.engine.Synthesize(ctx, req)
	}
	return jobs.NewRunner(a.jobs, a.engine, nil).Synthesize(ctx, req, jobs.RunOptions{
		ProjectID: a.openID.Peek(), Key: key, Priority: priority,
	})
}

func (a *app) convertTask(ctx context.Context, req engine.Conversion, key string, priority jobs.Priority) ([]byte, error) {
	if a.jobs == nil || a.engine == nil {
		if a.engine == nil {
			return nil, fmt.Errorf("引擎未初始化")
		}
		return a.engine.Convert(ctx, req)
	}
	return jobs.NewRunner(a.jobs, a.engine, nil).Convert(ctx, req, jobs.RunOptions{
		ProjectID: a.openID.Peek(), Key: key, Priority: priority,
	})
}

func (a *app) transcribeTask(ctx context.Context, req engine.Transcription, key string, priority jobs.Priority) (engine.Transcript, error) {
	if a.jobs == nil || a.engine == nil {
		if a.engine == nil {
			return engine.Transcript{}, fmt.Errorf("引擎未初始化")
		}
		return a.engine.Transcribe(ctx, req)
	}
	return jobs.NewRunner(a.jobs, a.engine, nil).Transcribe(ctx, req, jobs.RunOptions{
		ProjectID: a.openID.Peek(), Key: key, Priority: priority,
	})
}
