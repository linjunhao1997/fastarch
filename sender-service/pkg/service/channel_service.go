package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-dev-frame/sponge/pkg/krand"
	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	"sender-service/pkg/model"
)

var _ sender_v1.ChannelServiceServer = (*ChannelService)(nil)

// ChannelService 发送渠道 CRUD（消息中心出口配置），按数据命名空间隔离（ADR-0010）。
// secret 只写不读：响应只回传「是否已配置」。
type ChannelService struct {
	db            *gorm.DB
	applicationId int64
	application   *common_v1.ApplicationSummary
}

// NewChannelService 构建渠道服务；application 为可选展示摘要（生产由 server 注入配置）。
func NewChannelService(db *gorm.DB, applicationId int64, application ...*common_v1.ApplicationSummary) *ChannelService {
	s := &ChannelService{db: db, applicationId: applicationId}
	if len(application) > 0 {
		s.application = application[0]
	}
	return s
}

func (s *ChannelService) CreateChannel(ctx context.Context, req *sender_v1.CreateChannelRequest) (*sender_v1.MessageChannel, error) {
	code := strings.TrimSpace(req.Code)
	name := strings.TrimSpace(req.Name)
	if code == "" || name == "" {
		return nil, status.Error(codes.InvalidArgument, "渠道 code 与名称不能为空")
	}
	typ := normalizeChannelType(req.Type)
	if typ == "" {
		return nil, status.Errorf(codes.InvalidArgument, "渠道类型不支持：%s", req.Type)
	}
	if (typ == model.ChannelTypeWebhook || typ == model.ChannelTypeFeishu || typ == model.ChannelTypeIm) &&
		strings.TrimSpace(req.WebhookUrl) == "" {
		return nil, status.Error(codes.InvalidArgument, "webhook 类型必须填写投递地址")
	}
	now := time.Now()
	operator := operatorFromContext(ctx)
	nsId := dataNamespaceId(ctx, 1)
	ch := model.MessageChannel{
		Id:            krand.NewID(),
		ApplicationId: s.applicationId,
		NamespaceId:   nsId,
		Code:          code,
		Name:          name,
		Type:          typ,
		WebhookUrl:    strings.TrimSpace(req.WebhookUrl),
		Secret:        req.Secret,
		Enabled:       req.Enabled,
		Remark:        req.Remark,
		Version:       1,
		CreatedBy:     operator,
		UpdatedBy:     operator,
		CreateTime:    now,
		UpdateTime:    now,
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.MessageChannel{}).
			Where(model.MessageChannelColumnNamespaceId, nsId).
			Where(model.MessageChannelColumnCode, code).
			Where(model.MessageChannelColumnIsDeleted, false).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrChannelCodeDuplicated
		}
		return tx.Select(model.MessageChannelFields).Create(&ch).Error
	})
	if err != nil {
		return nil, err
	}
	return s.channelToPb(ctx, ch), nil
}

func (s *ChannelService) GetChannel(ctx context.Context, req *common_v1.GetRequest) (*sender_v1.MessageChannel, error) {
	ch, err := s.findChannel(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return s.channelToPb(ctx, ch), nil
}

func (s *ChannelService) ListChannels(ctx context.Context, req *sender_v1.ListChannelsRequest) (*sender_v1.ListChannelsResponse, error) {
	limit, offset := limitAndOffset(req.CurrentPage, req.PageSize)
	nsId := dataNamespaceId(ctx, 1)
	build := func() *gorm.DB {
		q := s.db.WithContext(ctx).Model(&model.MessageChannel{}).
			Where(model.MessageChannelColumnNamespaceId, nsId).
			Where(model.MessageChannelColumnIsDeleted, false)
		if keyword := strings.TrimSpace(req.Keyword); keyword != "" {
			like := "%" + keyword + "%"
			q = q.Where("("+model.MessageChannelColumnCode+" LIKE ? OR "+model.MessageChannelColumnName+" LIKE ?)", like, like)
		}
		if typ := strings.TrimSpace(req.Type); typ != "" {
			q = q.Where(model.MessageChannelColumnType, typ)
		}
		return q
	}
	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, err
	}
	var list []model.MessageChannel
	if err := build().
		Select(model.MessageChannelFields).
		Order(model.MessageChannelColumnId + " ASC").
		Limit(limit).Offset(offset).
		Find(&list).Error; err != nil {
		return nil, err
	}
	out := make([]*sender_v1.MessageChannel, 0, len(list))
	for _, ch := range list {
		out = append(out, s.channelToPb(ctx, ch))
	}
	return &sender_v1.ListChannelsResponse{
		Page:     pageOf(req.CurrentPage, req.PageSize, total),
		Channels: out,
	}, nil
}

func (s *ChannelService) UpdateChannel(ctx context.Context, req *sender_v1.UpdateChannelRequest) (*emptypb.Empty, error) {
	ch, err := s.findChannel(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	nsId := ch.NamespaceId
	updates := map[string]any{}
	if code := strings.TrimSpace(req.Code); code != "" && code != ch.Code {
		var count int64
		if err := s.db.WithContext(ctx).Model(&model.MessageChannel{}).
			Where(model.MessageChannelColumnNamespaceId, nsId).
			Where(model.MessageChannelColumnCode, code).
			Where(model.MessageChannelColumnIsDeleted, false).
			Count(&count).Error; err != nil {
			return nil, err
		}
		if count > 0 {
			return nil, ErrChannelCodeDuplicated
		}
		updates[model.MessageChannelColumnCode] = code
	}
	if name := strings.TrimSpace(req.Name); name != "" {
		updates[model.MessageChannelColumnName] = name
	}
	if typ := strings.TrimSpace(req.Type); typ != "" {
		norm := normalizeChannelType(typ)
		if norm == "" {
			return nil, status.Errorf(codes.InvalidArgument, "渠道类型不支持：%s", typ)
		}
		updates[model.MessageChannelColumnType] = norm
	}
	if url := strings.TrimSpace(req.WebhookUrl); url != "" {
		updates[model.MessageChannelColumnWebhookUrl] = url
	}
	if req.Secret != "" {
		updates[model.MessageChannelColumnSecret] = req.Secret
	}
	updates[model.MessageChannelColumnEnabled] = req.Enabled
	if req.Remark != "" {
		updates[model.MessageChannelColumnRemark] = req.Remark
	}
	updates[model.MessageChannelColumnUpdateTime] = time.Now()
	updates[model.MessageChannelColumnUpdatedBy] = operatorFromContext(ctx)
	updates[model.MessageChannelColumnVersion] = gorm.Expr(model.MessageChannelColumnVersion + " + 1")

	result := s.db.WithContext(ctx).Model(&model.MessageChannel{}).
		Where(model.MessageChannelColumnId, req.Id).
		Where(model.MessageChannelColumnNamespaceId, nsId).
		Where(model.MessageChannelColumnVersion, req.Version).
		Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrUpdateChannelBusy
	}
	return &emptypb.Empty{}, nil
}

func (s *ChannelService) DeleteChannel(ctx context.Context, req *common_v1.GetRequest) (*emptypb.Empty, error) {
	ch, err := s.findChannel(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	suffix := "(已删除_" + now.Format("20060102150405.000") + ")"
	result := s.db.WithContext(ctx).Model(&model.MessageChannel{}).
		Where(model.MessageChannelColumnId, ch.Id).
		Where(model.MessageChannelColumnNamespaceId, ch.NamespaceId).
		Updates(map[string]any{
			model.MessageChannelColumnIsDeleted:  true,
			model.MessageChannelColumnCode:       ch.Code + suffix,
			model.MessageChannelColumnUpdateTime: now,
			model.MessageChannelColumnUpdatedBy:  operatorFromContext(ctx),
			model.MessageChannelColumnVersion:    ch.Version + 1,
		})
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrChannelNotFound
	}
	return &emptypb.Empty{}, nil
}

func (s *ChannelService) findChannel(ctx context.Context, id int64) (model.MessageChannel, error) {
	var ch model.MessageChannel
	err := s.db.WithContext(ctx).
		Select(model.MessageChannelFields).
		Where(model.MessageChannelColumnId, id).
		Where(model.MessageChannelColumnNamespaceId, dataNamespaceId(ctx, 1)).
		Where(model.MessageChannelColumnIsDeleted, false).
		First(&ch).Error
	if err != nil {
		return model.MessageChannel{}, translateNotFound(err, ErrChannelNotFound)
	}
	return ch, nil
}

// normalizeChannelType 收敛类型取值：空按 webhook（最常见），未知返回空串由调用方报错。
func normalizeChannelType(t string) string {
	switch strings.TrimSpace(strings.ToLower(t)) {
	case "":
		return model.ChannelTypeWebhook
	case model.ChannelTypeFeishu:
		return model.ChannelTypeFeishu
	case model.ChannelTypeWebhook:
		return model.ChannelTypeWebhook
	case model.ChannelTypeEmail:
		return model.ChannelTypeEmail
	case model.ChannelTypeSms:
		return model.ChannelTypeSms
	case model.ChannelTypeIm:
		return model.ChannelTypeIm
	case model.ChannelTypeTest:
		return model.ChannelTypeTest
	default:
		return ""
	}
}

func (s *ChannelService) channelToPb(ctx context.Context, m model.MessageChannel) *sender_v1.MessageChannel {
	return &sender_v1.MessageChannel{
		Id:               toString(m.Id),
		Code:             m.Code,
		Name:             m.Name,
		Type:             m.Type,
		WebhookUrl:       m.WebhookUrl,
		SecretConfigured: m.Secret != "",
		Enabled:          m.Enabled,
		Remark:           m.Remark,
		Version:          m.Version,
		CreatedBy:        m.CreatedBy,
		UpdatedBy:        m.UpdatedBy,
		CreateTime:       timestamppb.New(m.CreateTime),
		UpdateTime:       timestamppb.New(m.UpdateTime),
		Application:      dataApplicationSummary(ctx, s.application),
	}
}

// describeChannel 供错误信息使用，避免拼出密钥。
func describeChannel(m model.MessageChannel) string {
	return fmt.Sprintf("%s(%s)", m.Code, m.Type)
}
