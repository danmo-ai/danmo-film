package scriptparse

import (
	"fmt"
	"math"
	"strings"
)

// BuildPrevizPrompt renders the hand-off brief for an external 3D/white-model
// agent. Film does not launch Blender: the operator copies this exact brief,
// renders a blockout elsewhere, then uploads the clip as a motion guide.
func BuildPrevizPrompt(pipe *ScriptPipeline, g ShotGroupPlan, outputSize string) string {
	if pipe == nil || len(g.ShotIDs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("你是一名专业 3D 预演师。请根据以下锁定数据制作一段白模预演（blockout/animatic）。\n")
	b.WriteString("只做空间体块、人物粗模、站位、朝向、视线、动作节拍、机位与运镜；不要做写实材质、灯光氛围、人物五官、服装、毛发、手指细节、口型或正式配音。\n\n")

	b.WriteString("## 输出要求\n")
	b.WriteString(fmt.Sprintf("- 一个连续镜头，总时长 %.3f 秒，24 fps。\n", g.DurationSec))
	if strings.TrimSpace(outputSize) != "" {
		b.WriteString(fmt.Sprintf("- 输出分辨率：%s，保持该画幅比例。\n", strings.TrimSpace(outputSize)))
	} else {
		b.WriteString("- 输出画幅按分镜画幅比例；不要改成横屏或方屏。\n")
	}
	b.WriteString("- 输出 MP4；每帧都要稳定，最终帧数必须精确落在时长上。\n")
	b.WriteString("- 背景使用中性浅灰；人物、场景和道具使用不同明度的灰模材质，不贴图。\n")
	b.WriteString("- 人物用直立胶囊或圆柱替身，脚底贴地，标准身高约 1.75 米；不要让人物躺倒或悬空。\n")
	b.WriteString("- kind=wall 的空间使用“地板 + 四角柱/矮墙”的剖切形式，不要生成会挡住相机的整面实心墙。\n")
	b.WriteString("- 严格保持一个连续机位；不要切镜、不要越轴、不要镜像人物画面左右或持物手。\n")
	b.WriteString("- 相机位置、目标点、焦距、人物站位和动作必须与下方数据一致；不要自行改构图。\n\n")

	cursor := 0.0
	shotIndex := 0
	for _, shotID := range g.ShotIDs {
		sh := shotByID(pipe, shotID)
		if sh == nil {
			continue
		}
		shotIndex++
		start, end := cursor, cursor+sh.DurationSec
		b.WriteString(fmt.Sprintf("## 镜头 %d · %s · %.2f 秒（组内 %.2f–%.2fs）\n", shotIndex, sh.ShotID, sh.DurationSec, start, end))
		if strings.TrimSpace(sh.ShotSize) != "" || strings.TrimSpace(sh.Composition) != "" {
			b.WriteString(fmt.Sprintf("- 景别/构图：%s %s\n", strings.TrimSpace(sh.ShotSize), strings.TrimSpace(sh.Composition)))
		}
		if strings.TrimSpace(sh.VisualAction) != "" {
			b.WriteString(fmt.Sprintf("- 画面动作：%s\n", strings.TrimSpace(sh.VisualAction)))
		}

		space := spaceForShot(pipe, *sh)
		if space != nil {
			b.WriteString(fmt.Sprintf("\n### 空间：%s（%s）\n", space.Name, space.LocationID))
			b.WriteString("米制，Z 轴向上。实体 position 是底面中心，position.z 是它所在的地面/安装高度；dimensions 是 X/Y/Z 尺寸。\n")
			for _, entity := range space.Entities {
				b.WriteString(fmt.Sprintf("- %s（%s，kind=%s，shape=%s）：position=(%.3f, %.3f, %.3f)，dimensions=(%.3f, %.3f, %.3f)",
					entity.Name, entity.EntityID, entity.Kind, entity.NormalizedShape(),
					entity.Position.X, entity.Position.Y, entity.Position.Z,
					entity.Dimensions.X, entity.Dimensions.Y, entity.Dimensions.Z))
				if entity.YawDeg != 0 {
					b.WriteString(fmt.Sprintf("，yaw=%.1f°", entity.YawDeg))
				}
				if entity.ParentID != "" {
					b.WriteString(fmt.Sprintf("，parent=%s", entity.ParentID))
				}
				b.WriteString("\n")
			}
		}

		if sh.Spatial != nil {
			cam := sh.Spatial.Camera
			b.WriteString("\n### 相机\n")
			b.WriteString(fmt.Sprintf("- 起始机位：position=(%.3f, %.3f, %.3f)，target=(%.3f, %.3f, %.3f)，lens=%.1fmm，sensor=%.1fmm",
				cam.Start.Position.X, cam.Start.Position.Y, cam.Start.Position.Z,
				cam.Start.Target.X, cam.Start.Target.Y, cam.Start.Target.Z,
				cam.Start.LensMM, cam.Start.SensorWidthMM))
			if cam.StationName != "" || cam.TargetName != "" {
				b.WriteString(fmt.Sprintf("（%s → %s）", cam.StationName, cam.TargetName))
			}
			b.WriteString("\n")
			if cam.Movement != "" && cam.Movement != "static" {
				b.WriteString(fmt.Sprintf("- 结束机位：position=(%.3f, %.3f, %.3f)，target=(%.3f, %.3f, %.3f)\n",
					cam.End.Position.X, cam.End.Position.Y, cam.End.Position.Z,
					cam.End.Target.X, cam.End.Target.Y, cam.End.Target.Z))
			}
			b.WriteString(fmt.Sprintf("- 运镜：%s；画幅比 %.4f。不要改变运镜路径和起止机位。\n", firstNonEmpty(cam.Movement, "static"), cam.FrameAspect))
			// Film's own projection uses the sensor on the horizontal axis. A DCC
			// that auto-fits vertically in portrait renders a different shot.
			if cam.Start.LensMM > 0 && cam.FrameAspect > 0 {
				halfW := cam.Start.SensorWidthMM / (2 * cam.Start.LensMM)
				hfov := 2 * math.Atan(halfW) * 180 / math.Pi
				vfov := 2 * math.Atan(halfW/cam.FrameAspect) * 180 / math.Pi
				b.WriteString(fmt.Sprintf("- 传感器适配：水平方向（sensor_fit=HORIZONTAL），本机水平视角 %.1f°、垂直视角 %.1f°。若你的工具在竖屏下默认按垂直适配传感器，必须显式改为水平，否则人物会被裁出画。\n", hfov, vfov))
			}
			if sh.Spatial.Axis != nil {
				axis := sh.Spatial.Axis
				b.WriteString(fmt.Sprintf("- 关系轴：%s → %s，本镜在 %s 侧；不要越轴。\n", axis.FromName, axis.ToName, axis.Side))
			}
			if len(sh.Spatial.Entry) > 0 {
				b.WriteString("\n### 人物替身\n")
				for _, mark := range sh.Spatial.Entry {
					name := firstNonEmpty(characterName(pipe, mark.CharacterID), mark.CharacterID)
					propText := ""
					for _, prop := range mark.HandProps {
						if text := blockingHandPropPrompt(pipe, prop); text != "" {
							if propText != "" {
								propText += "；"
							}
							propText += text
						}
					}
					gaze := firstNonEmpty(mark.GazeName, mark.GazeRef)
					b.WriteString(fmt.Sprintf("- %s：入场 position=(%.3f, %.3f, %.3f)", name, mark.Position.X, mark.Position.Y, mark.Position.Z))
					if exit := markByCharacter(sh.Spatial.Exit, mark.CharacterID); exit != nil {
						b.WriteString(fmt.Sprintf("，结束 position=(%.3f, %.3f, %.3f)", exit.Position.X, exit.Position.Y, exit.Position.Z))
					}
					if gaze != "" {
						b.WriteString("，视线看向 " + gaze)
					}
					if propText != "" {
						b.WriteString("，" + propText)
					}
					b.WriteString("\n")
				}
			}
		}

		if sh.Blocking != nil {
			if blocking := shotBlockingPrompt(pipe, sh.Blocking); strings.TrimSpace(blocking) != "" {
				b.WriteString("\n### 画面站位\n")
				b.WriteString(blocking)
				b.WriteString("\n")
			}
			if sh.Blocking.AxisDescription != "" {
				b.WriteString("- 轴线定义：" + sh.Blocking.AxisDescription + "\n")
			}
		}

		if performance := shotPerformancePrompt(pipe, sh.PerformancePlans); strings.TrimSpace(performance) != "" {
			b.WriteString("\n### 表演节拍\n")
			b.WriteString(performance)
			b.WriteString("\n")
		}
		if len(sh.DialogueLines) > 0 {
			b.WriteString("\n### 台词时点（仅用于动作/口型节拍，不要生成配音）\n")
			for _, line := range sh.DialogueLines {
				speaker := firstNonEmpty(line.SpeakerName, characterName(pipe, line.SpeakerID), line.SpeakerID)
				b.WriteString(fmt.Sprintf("- %.2f–%.2fs %s：%s\n", line.StartSec, line.EndSec, speaker, line.Text))
			}
		}
		if sh.StartState != "" || sh.EndState != "" {
			b.WriteString(fmt.Sprintf("\n### 起止\n- 开始：%s\n- 结束：%s\n", sh.StartState, sh.EndState))
		}
		b.WriteString("\n")
		cursor = end
	}

	b.WriteString("## 交付\n")
	b.WriteString("- 只输出一个 MP4 文件，分辨率、画幅、帧率和时长按上方要求。\n")
	b.WriteString("- 保持相机与人物在同一空间坐标中；人物脚底贴地，房间/车辆使用剖切墙体。\n")
	b.WriteString("- 渲染完成后回到 Film，把视频作为该镜头组的“白模参考视频”上传并绑定。\n")
	return strings.TrimSpace(b.String()) + "\n"
}
