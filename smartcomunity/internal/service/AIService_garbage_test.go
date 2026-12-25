package service

import (
	"errors"
	"testing"
)

func TestParseGarbageRecognitionResult(t *testing.T) {
	t.Run("confirmed single object", func(t *testing.T) {
		got, err := parseGarbageRecognitionResult(`{"recognized":true,"points":25,"reason":"识别到多个塑料瓶和易拉罐，均属于可回收物，归类整齐，奖励 25 积分。"}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Points != 25 || got.Reason != "识别到多个塑料瓶和易拉罐，均属于可回收物，归类整齐，奖励 25 积分。" {
			t.Fatalf("got %+v, want points=25 and preserved reason", got)
		}
	})

	t.Run("declined object preserves model reason", func(t *testing.T) {
		_, err := parseGarbageRecognitionResult(`{"recognized":false,"points":0,"reason":"塑料瓶属于可回收物，请投放到蓝色可回收物桶后再拍照上传。"}`)
		if !errors.Is(err, ErrGarbageNotRecognized) {
			t.Fatalf("err = %v, want ErrGarbageNotRecognized", err)
		}
		if err.Error() != "塑料瓶属于可回收物，请投放到蓝色可回收物桶后再拍照上传。" {
			t.Fatalf("err.Error() = %q, want model reason", err.Error())
		}
	})

	t.Run("declined object without reason uses default message", func(t *testing.T) {
		_, err := parseGarbageRecognitionResult(`{"recognized":false,"points":0,"reason":"   "}`)
		if !errors.Is(err, ErrGarbageNotRecognized) {
			t.Fatalf("err = %v, want ErrGarbageNotRecognized", err)
		}
		if err.Error() != ErrGarbageNotRecognized.Error() {
			t.Fatalf("err.Error() = %q, want %q", err.Error(), ErrGarbageNotRecognized.Error())
		}
	})

	t.Run("single element array accepted", func(t *testing.T) {
		got, err := parseGarbageRecognitionResult(`[{"recognized":true,"points":22,"reason":"袋中塑料瓶属于可回收物，集中整理良好，奖励 22 积分。"}]`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Points != 22 || got.Reason != "袋中塑料瓶属于可回收物，集中整理良好，奖励 22 积分。" {
			t.Fatalf("got %+v, want points=22", got)
		}
	})

	t.Run("multi element array caps points at 50 and deduplicates reasons", func(t *testing.T) {
		got, err := parseGarbageRecognitionResult(`[
			{"recognized":true,"points":30,"reason":"塑料瓶为可回收物"},
			{"recognized":true,"points":30,"reason":"易拉罐为可回收物"},
			{"recognized":true,"points":10,"reason":"塑料瓶为可回收物"}
		]`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Points != 50 {
			t.Fatalf("points = %d, want 50", got.Points)
		}
		if got.Reason != "塑料瓶为可回收物；易拉罐为可回收物" {
			t.Fatalf("reason = %q, want deduplicated joined reason", got.Reason)
		}
	})

	t.Run("mixed true and false array rejects without awarding points", func(t *testing.T) {
		_, err := parseGarbageRecognitionResult(`[
			{"recognized":true,"points":20,"reason":"塑料瓶为可回收物"},
			{"recognized":false,"points":0,"reason":"背景有混投现象"}
		]`)
		if !errors.Is(err, ErrGarbageNotRecognized) {
			t.Fatalf("err = %v, want ErrGarbageNotRecognized", err)
		}
		if err.Error() != "背景有混投现象" {
			t.Fatalf("err.Error() = %q, want rejection reason", err.Error())
		}
	})

	t.Run("wrapped text array unwraps markdown json", func(t *testing.T) {
		raw := `[{"text":"` + "```json\\n{\\\"recognized\\\":false,\\\"points\\\":0,\\\"reason\\\":\\\"纯色图片未拍到垃圾\\\"}\\n```" + `"}]`
		_, err := parseGarbageRecognitionResult(raw)
		if !errors.Is(err, ErrGarbageNotRecognized) {
			t.Fatalf("err = %v, want ErrGarbageNotRecognized", err)
		}
		if err.Error() != "纯色图片未拍到垃圾" {
			t.Fatalf("err.Error() = %q, want unwrapped reason", err.Error())
		}
	})

	t.Run("rejects malformed or unconfirmed outputs", func(t *testing.T) {
		cases := []struct {
			name string
			raw  string
		}{
			{"grounding box array", `[{"box_2d":[0,0,1000,1000],"label":"塑料瓶"}]`},
			{"hallucinated tool call", `[{"id":"chatcmpl-tool-1","type":"function","function":{"name":"read_image","arguments":"{}"}}]`},
			{"missing recognized", `{"points":20,"reason":"塑料瓶"}`},
			{"missing points", `{"recognized":true,"reason":"塑料瓶"}`},
			{"points out of range", `{"recognized":true,"points":51,"reason":"塑料瓶"}`},
			{"empty reason on pass", `{"recognized":true,"points":10,"reason":"   "}`},
			{"truncated json", `{"recognized":true,"points":20,"reason":"塑料瓶"`},
			{"empty array", `[]`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, err := parseGarbageRecognitionResult(tc.raw)
				if err == nil {
					t.Fatalf("expected error for %s, got %+v", tc.name, got)
				}
				if errors.Is(err, ErrGarbageNotRecognized) {
					t.Fatalf("expected format error for %s, got ErrGarbageNotRecognized: %v", tc.name, err)
				}
			})
		}
	})
}
