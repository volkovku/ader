package piper

import "testing"

func TestAutomaticVoice(t *testing.T) {
	for tag, want := range map[string]string{"ru-RU": "ru_RU-dmitri-medium.onnx", "en-GB": "en_US-ljspeech-medium.onnx", "fr-FR": "", "": ""} {
		got, err := automaticVoice(tag)
		if (err == nil) != (want != "") || got != want {
			t.Errorf("voice for %q = %q, %v; want %q", tag, got, err, want)
		}
	}
}
