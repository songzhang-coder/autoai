package agentloop

import (
	"context"
	"errors"
	"strings"
	"time"
)

// BotInput 本尊常驻 loop 的一次开口：用户说话、intro、或 scheduled wake。
type BotInput struct {
	Text   string
	Beat   string
	Images []ImageBlob
}

// BotServeHooks 宿主在每轮模型前后挂接：合并唤醒词、收工 park、进度、压缩等。
type BotServeHooks struct {
	// Prepare 在 RunTurn 前改写本轮输入（如 ConsumeScheduled 填 wake 正文）。
	Prepare func(ctx context.Context, input BotInput) (BotInput, error)
	// AfterTurn 在 RunTurn 返回后调用；返回的 parkUntil 非零时，serve 会等到该时刻或被 inbox 提前叫醒。
	// parkBeat 是到点应开的 beat（wake）；parkUntil 为零则一直等到下一条 inbox。
	AfterTurn func(ctx context.Context, beat string) (parkUntil time.Time, parkBeat string, err error)
	// TurnTimeout 单轮模型上限；0 表示不另加超时（仍受 serve ctx 约束）。
	TurnTimeout time.Duration
}

// BotServe 本尊永远 loop：冷启动后挂起等 inbox / 闹钟，收到输入就直接 RunTurn，不拆会话。
// ctx 取消或会话 Close 后返回。
func (s *Session) BotServe(ctx context.Context, inbox <-chan BotInput, hooks BotServeHooks, sink Sink) error {
	if s == nil {
		return errors.New("session is nil")
	}
	if inbox == nil {
		return errors.New("inbox is required")
	}
	var parkUntil time.Time
	var parkBeat string
	for {
		if !s.Alive() {
			return errors.New("session is closed")
		}
		input, err := waitBotInput(ctx, inbox, parkUntil, parkBeat)
		if err != nil {
			return err
		}
		parkUntil = time.Time{}
		parkBeat = ""
		if hooks.Prepare != nil {
			prepared, prepErr := hooks.Prepare(ctx, input)
			if prepErr != nil {
				return prepErr
			}
			input = prepared
		}
		beat := strings.TrimSpace(input.Beat)
		turnCtx := ctx
		var turnCancel context.CancelFunc
		if hooks.TurnTimeout > 0 {
			turnCtx, turnCancel = context.WithTimeout(ctx, hooks.TurnTimeout)
		}
		turnErr := s.RunTurnOpts(turnCtx, input.Text, TurnOptions{Beat: beat}, sink, input.Images...)
		if turnCancel != nil {
			turnCancel()
		}
		if hooks.AfterTurn != nil {
			next, nextBeat, afterErr := hooks.AfterTurn(ctx, beat)
			if afterErr != nil {
				return afterErr
			}
			parkUntil = next
			parkBeat = strings.TrimSpace(nextBeat)
		}
		if turnErr != nil && !errors.Is(turnErr, context.Canceled) {
			// 单轮失败不拆 serve：继续等下一次输入（宿主可在 AfterTurn 里记日志）。
			continue
		}
		if errors.Is(turnErr, context.Canceled) && ctx.Err() != nil {
			return context.Canceled
		}
	}
}

func waitBotInput(ctx context.Context, inbox <-chan BotInput, parkUntil time.Time, parkBeat string) (BotInput, error) {
	alarmBeat := strings.TrimSpace(parkBeat)
	if alarmBeat == "" {
		alarmBeat = "wake"
	}
	if !parkUntil.IsZero() {
		delay := time.Until(parkUntil)
		if delay <= 0 {
			select {
			case <-ctx.Done():
				return BotInput{}, ctx.Err()
			case input, ok := <-inbox:
				if !ok {
					return BotInput{}, errors.New("bot inbox closed")
				}
				return input, nil
			default:
				return BotInput{Beat: alarmBeat}, nil
			}
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return BotInput{}, ctx.Err()
		case input, ok := <-inbox:
			if !ok {
				return BotInput{}, errors.New("bot inbox closed")
			}
			return input, nil
		case <-timer.C:
			select {
			case input, ok := <-inbox:
				if ok {
					return input, nil
				}
			default:
			}
			return BotInput{Beat: alarmBeat}, nil
		}
	}
	select {
	case <-ctx.Done():
		return BotInput{}, ctx.Err()
	case input, ok := <-inbox:
		if !ok {
			return BotInput{}, errors.New("bot inbox closed")
		}
		return input, nil
	}
}
