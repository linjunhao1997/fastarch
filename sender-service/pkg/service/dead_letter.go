package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/go-dev-frame/sponge/pkg/krand"
	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	"sender-service/pkg/dispatch"
	"sender-service/pkg/model"
)

// ErrDeadLetterNotFound 投递异常不存在（或不属于当前数据命名空间）。
var ErrDeadLetterNotFound = status.Error(codes.NotFound, "投递异常不存在")

// RecordDead 实现 dispatch.DeadRecorder：worker 在 ack 掉一条无法处理的消息前留痕。
// 这类消息连记录 id 都取不出来，只有原始消息体可查。
func (s *MessageService) RecordDead(ctx context.Context, m dispatch.DeadMessage) error {
	return s.insertDead(ctx, model.MessageDeadLetter{
		RecordId: m.RecordID,
		Reason:   m.Reason,
		Error:    m.Error,
		Payload:  m.Payload,
	})
}

// insertDead 落一条待处理异常；同一记录同一原因只留一条待处理，
// 避免补偿扫描反复重排同一条记录把台账刷成流水账。
func (s *MessageService) insertDead(ctx context.Context, in model.MessageDeadLetter) error {
	nsId := dataNamespaceId(ctx, 1)
	if in.RecordId != 0 {
		var exist model.MessageDeadLetter
		err := s.db.WithContext(ctx).Select(model.MessageDeadLetterColumnId).
			Where(model.MessageDeadLetterColumnNamespaceId, nsId).
			Where(model.MessageDeadLetterColumnRecordId, in.RecordId).
			Where(model.MessageDeadLetterColumnReason, in.Reason).
			Where(model.MessageDeadLetterColumnStatus, model.DeadStatusNew).
			Where(model.MessageDeadLetterColumnIsDeleted, false).
			First(&exist).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	now := time.Now()
	in.Id = krand.NewID()
	in.ApplicationId = s.applicationId
	in.NamespaceId = nsId
	in.Status = model.DeadStatusNew
	in.Error = clipString(in.Error, 500)
	in.Payload = clipString(in.Payload, 4000)
	in.Version = 1
	if in.CreatedBy == "" {
		in.CreatedBy = systemOperator
	}
	if in.UpdatedBy == "" {
		in.UpdatedBy = systemOperator
	}
	in.CreateTime = now
	in.UpdateTime = now
	return s.db.WithContext(ctx).Select(model.MessageDeadLetterFields).Create(&in).Error
}

// recordDeadOfRecord 用发送记录的快照补全异常台账：记录日后被删也还能看出坏在哪条通道。
func (s *MessageService) recordDeadOfRecord(ctx context.Context, rec model.MessageRecord, reason, errMsg string) {
	err := s.insertDead(ctx, model.MessageDeadLetter{
		RecordId:     rec.Id,
		Reason:       reason,
		Error:        errMsg,
		RetryCount:   rec.RetryCount,
		Channel:      rec.Channel,
		Recipient:    rec.Recipient,
		TemplateCode: rec.TemplateCode,
	})
	if err != nil {
		slog.Error("record dead letter failed", "record_id", rec.Id, "reason", reason, "error", err)
	}
}

// ListDeadLetters 投递异常分页列表，按发生时间倒序（最近放弃的排最前）。
func (s *MessageService) ListDeadLetters(ctx context.Context, req *sender_v1.ListDeadLettersRequest) (*sender_v1.ListDeadLettersResponse, error) {
	limit, offset := limitAndOffset(req.CurrentPage, req.PageSize)
	nsId := dataNamespaceId(ctx, 1)
	q := s.db.WithContext(ctx).Model(&model.MessageDeadLetter{}).
		Where(model.MessageDeadLetterColumnNamespaceId+" = ?", nsId).
		Where(model.MessageDeadLetterColumnIsDeleted+" = false")
	if keyword := strings.TrimSpace(req.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		q = q.Where("("+model.MessageDeadLetterColumnRecipient+" LIKE ? OR "+model.MessageDeadLetterColumnTemplateCode+" LIKE ?)", like, like)
	}
	if req.Status != "" {
		q = q.Where(model.MessageDeadLetterColumnStatus+" = ?", req.Status)
	}
	if req.Reason != "" {
		q = q.Where(model.MessageDeadLetterColumnReason+" = ?", req.Reason)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []model.MessageDeadLetter
	if err := q.Select(model.MessageDeadLetterFields).
		Order(model.MessageDeadLetterColumnCreateTime + " DESC, " + model.MessageDeadLetterColumnId + " DESC").
		Limit(limit).Offset(offset).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	list := make([]*sender_v1.DeadLetter, 0, len(rows))
	for _, row := range rows {
		list = append(list, deadLetterToPb(row))
	}
	return &sender_v1.ListDeadLettersResponse{Page: pageOf(req.CurrentPage, req.PageSize, total), DeadLetters: list}, nil
}

// RequeueDeadLetter 重投：把关联记录重置成待发送并重新排队。
// 关联记录已不存在（被删/脏消息）时不给重投，避免制造一条永远失败的消息。
func (s *MessageService) RequeueDeadLetter(ctx context.Context, req *common_v1.GetRequest) (*sender_v1.DeadLetter, error) {
	nsId := dataNamespaceId(ctx, 1)
	operator := operatorFromContext(ctx)
	dead, err := s.findDeadLetter(ctx, nsId, req.Id)
	if err != nil {
		return nil, err
	}
	if dead.Status != model.DeadStatusNew {
		return nil, status.Errorf(codes.FailedPrecondition, "只有待处理的异常可以重投（当前 %s）", dead.Status)
	}
	if dead.RecordId == 0 {
		return nil, status.Error(codes.FailedPrecondition, "这条异常没有关联发送记录，无法重投，只能忽略")
	}
	var rec model.MessageRecord
	if err := s.db.WithContext(ctx).Select(model.MessageRecordFields).
		Where(model.MessageRecordColumnId, dead.RecordId).
		Where(model.MessageRecordColumnNamespaceId, nsId).
		Where(model.MessageRecordColumnIsDeleted, false).
		First(&rec).Error; err != nil {
		return nil, status.Error(codes.FailedPrecondition, "关联的发送记录已删除或不存在，只能忽略")
	}
	if rec.SendStatus == model.SendStatusSent {
		return nil, status.Error(codes.FailedPrecondition, "关联的发送记录已经发送成功，无需重投")
	}
	now := time.Now()
	if err := s.db.WithContext(ctx).Model(&model.MessageRecord{}).
		Where(model.MessageRecordColumnId, rec.Id).
		Updates(map[string]any{
			model.MessageRecordColumnSendStatus:  model.SendStatusPending,
			model.MessageRecordColumnFailReason:  "",
			model.MessageRecordColumnRetryCount:  0,
			model.MessageRecordColumnNextRetryAt: nil,
			model.MessageRecordColumnVersion:     rec.Version + 1,
			model.MessageRecordColumnUpdatedBy:   operator,
			model.MessageRecordColumnUpdateTime:  now,
		}).Error; err != nil {
		return nil, err
	}
	rec.SendStatus = model.SendStatusPending
	rec.RetryCount = 0
	rec.NextRetryAt = nil
	rec.FailReason = ""
	rec.Version++
	rec.UpdateTime = now
	s.enqueueOrDeliver(ctx, rec)

	dead.Status = model.DeadStatusRequeued
	dead.Version++
	dead.UpdatedBy = operator
	dead.UpdateTime = now
	if err := s.db.WithContext(ctx).Model(&model.MessageDeadLetter{}).
		Where(model.MessageDeadLetterColumnId, dead.Id).
		Updates(map[string]any{
			model.MessageDeadLetterColumnStatus:     model.DeadStatusRequeued,
			model.MessageDeadLetterColumnVersion:    dead.Version,
			model.MessageDeadLetterColumnUpdatedBy:  operator,
			model.MessageDeadLetterColumnUpdateTime: now,
		}).Error; err != nil {
		return nil, err
	}
	return deadLetterToPb(dead), nil
}

// DiscardDeadLetter 忽略：确认不再重投，只留痕。
func (s *MessageService) DiscardDeadLetter(ctx context.Context, req *common_v1.GetRequest) (*sender_v1.DeadLetter, error) {
	nsId := dataNamespaceId(ctx, 1)
	operator := operatorFromContext(ctx)
	dead, err := s.findDeadLetter(ctx, nsId, req.Id)
	if err != nil {
		return nil, err
	}
	if dead.Status != model.DeadStatusNew {
		return nil, status.Errorf(codes.FailedPrecondition, "只有待处理的异常可以忽略（当前 %s）", dead.Status)
	}
	now := time.Now()
	dead.Status = model.DeadStatusDiscarded
	dead.Version++
	dead.UpdatedBy = operator
	dead.UpdateTime = now
	if err := s.db.WithContext(ctx).Model(&model.MessageDeadLetter{}).
		Where(model.MessageDeadLetterColumnId, dead.Id).
		Updates(map[string]any{
			model.MessageDeadLetterColumnStatus:     model.DeadStatusDiscarded,
			model.MessageDeadLetterColumnVersion:    dead.Version,
			model.MessageDeadLetterColumnUpdatedBy:  operator,
			model.MessageDeadLetterColumnUpdateTime: now,
		}).Error; err != nil {
		return nil, err
	}
	return deadLetterToPb(dead), nil
}

func (s *MessageService) findDeadLetter(ctx context.Context, nsId int64, id int64) (model.MessageDeadLetter, error) {
	var dead model.MessageDeadLetter
	err := s.db.WithContext(ctx).Select(model.MessageDeadLetterFields).
		Where(model.MessageDeadLetterColumnId, id).
		Where(model.MessageDeadLetterColumnNamespaceId, nsId).
		Where(model.MessageDeadLetterColumnIsDeleted, false).
		First(&dead).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.MessageDeadLetter{}, ErrDeadLetterNotFound
	}
	if err != nil {
		return model.MessageDeadLetter{}, err
	}
	return dead, nil
}

func deadLetterToPb(m model.MessageDeadLetter) *sender_v1.DeadLetter {
	pb := &sender_v1.DeadLetter{
		Id:           toString(m.Id),
		Reason:       m.Reason,
		Error:        m.Error,
		Payload:      m.Payload,
		Status:       m.Status,
		RetryCount:   int32(m.RetryCount),
		Channel:      m.Channel,
		Recipient:    m.Recipient,
		TemplateCode: m.TemplateCode,
		CreateTime:   timestamppb.New(m.CreateTime),
		UpdateTime:   timestamppb.New(m.UpdateTime),
	}
	if m.RecordId != 0 {
		pb.RecordId = toString(m.RecordId)
	}
	return pb
}
