package client

import "github.com/lherron/wrkq/internal/wrkqapi"

// WorkstreamService reads batched workstream projections from the owner.
type WorkstreamService struct{ client *Client }

type WorkstreamTaskSelector = wrkqapi.WorkstreamTaskSelector
type WorkstreamTaskRow = wrkqapi.WorkstreamTaskRow
type WorkstreamActiveTaskRow = wrkqapi.WorkstreamActiveTaskRow
type WorkstreamTaskSummary = wrkqapi.WorkstreamTaskSummary
type WorkstreamTaskGraph = wrkqapi.WorkstreamTaskGraph
type WorkstreamTimelineCommentKey = wrkqapi.WorkstreamTimelineCommentKey
type WorkstreamTimelineTaskKey = wrkqapi.WorkstreamTimelineTaskKey
type WorkstreamTimelineAttachment = wrkqapi.WorkstreamTimelineAttachment
type WorkstreamTaskSummaryParams = wrkqapi.WorkstreamTaskSummaryParams
type WorkstreamTaskSummaryResult = wrkqapi.WorkstreamTaskSummaryResult
type WorkstreamTaskGraphParams = wrkqapi.WorkstreamTaskGraphParams
type WorkstreamTaskGraphResult = wrkqapi.WorkstreamTaskGraphResult
type WorkstreamTaskDoneParams = wrkqapi.WorkstreamTaskDoneParams
type WorkstreamTaskDoneResult = wrkqapi.WorkstreamTaskDoneResult
type WorkstreamTimelineKeysParams = wrkqapi.WorkstreamTimelineKeysParams
type WorkstreamTimelineKeysResult = wrkqapi.WorkstreamTimelineKeysResult
type WorkstreamTimelineRowsParams = wrkqapi.WorkstreamTimelineRowsParams
type WorkstreamTimelineRowsResult = wrkqapi.WorkstreamTimelineRowsResult

func (s WorkstreamService) TaskSummary(p WorkstreamTaskSummaryParams) (*WorkstreamTaskSummaryResult, error) {
	var result WorkstreamTaskSummaryResult
	if err := s.client.call("wrkq.workstream.taskSummary", p, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s WorkstreamService) TaskGraph(p WorkstreamTaskGraphParams) (*WorkstreamTaskGraphResult, error) {
	var result WorkstreamTaskGraphResult
	if err := s.client.call("wrkq.workstream.taskGraph", p, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s WorkstreamService) TaskDone(p WorkstreamTaskDoneParams) (*WorkstreamTaskDoneResult, error) {
	var result WorkstreamTaskDoneResult
	if err := s.client.call("wrkq.workstream.taskDone", p, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s WorkstreamService) TimelineKeys(p WorkstreamTimelineKeysParams) (*WorkstreamTimelineKeysResult, error) {
	var result WorkstreamTimelineKeysResult
	if err := s.client.call("wrkq.workstream.timelineKeys", p, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s WorkstreamService) TimelineRows(p WorkstreamTimelineRowsParams) (*WorkstreamTimelineRowsResult, error) {
	var result WorkstreamTimelineRowsResult
	if err := s.client.call("wrkq.workstream.timelineRows", p, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
