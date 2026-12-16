package piper

// Versions and checksums come from the upstream release and PyPI file metadata.
var runtimeAssets = assetGroup{"python-3.12.12-piper-1.9.1-v1", []downloadAsset{
	{"Python 3.12.12", "https://github.com/astral-sh/python-build-standalone/releases/download/20251209/cpython-3.12.12%2B20251209-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz", 33189894, "0233aa8f4e8f3314a9be071f68a289f25f6c33b368ad8b2a1726c09981d00d2f", pythonArchive},
	{"Piper 1.9.1", "https://files.pythonhosted.org/packages/74/65/75adb1e3e82976aa38850c8db31bca2752f112b8536f5bafd43a39070648/piper_tts-1.9.1-cp39-abi3-manylinux_2_17_x86_64.manylinux2014_x86_64.manylinux_2_28_x86_64.whl", 34808703, "caf5a2daf52232266ba32e3f6084bec162ad1a56d81e72f5bae27bdee1ef5b63", wheelArchive},
	{"ONNX Runtime 1.32.0", "https://files.pythonhosted.org/packages/a3/81/55845186c20cba59f614991f4065dea148e48eeb9749893768c85ce64327/onnxruntime-1.32.0-cp312-cp312-manylinux_2_28_x86_64.whl", 27780211, "99e1074c4b2197accd5073052a465361be17b89c093b8ffb6e6bd8f986c52df8", wheelArchive},
	{"NumPy 2.5.5", "https://files.pythonhosted.org/packages/99/61/522b973ba38987b22a4a71beaed2ea6ac9fd4f687baaa2bc9a45100625e0/numpy-2.5.5-cp312-cp312-manylinux_2_27_x86_64.manylinux_2_28_x86_64.whl", 15720599, "704d819265e5d1064d932968e9ee85fff2103ccc78c05b878c06943ba27b8507", wheelArchive},
	{"FlatBuffers 26.12.11", "https://files.pythonhosted.org/packages/e6/7f/bcc7654037a71c703a330be75a85a76b0b548c8d0edbfe092a662d268724/flatbuffers-26.12.11-py3-none-any.whl", 30962, "d66fbef33012bcb895eed8254f91ced8c3d5ef4ed6019ae3fe96195edd53e6b3", wheelArchive},
	{"packaging 26.4", "https://files.pythonhosted.org/packages/ba/7b/5504f91c9c2733f693d7759e50ede5d27119d4da7e5836c46d3b5ff81d56/packaging-26.4-py3-none-any.whl", 140049, "81383611a09c1bc0b08b76e0fd5829d7c6824c65b27a6aee339da133f4233ea2", wheelArchive},
	{"pathvalidate 3.3.1", "https://files.pythonhosted.org/packages/9a/70/875f4a23bfc4731703a5835487d0d2fb999031bd415e7d17c0ae615c18b7/pathvalidate-3.3.1-py3-none-any.whl", 24305, "5263baab691f8e1af96092fa5137ee17df5bdfbd6cff1fcac4d6ef4bc2e1735f", wheelArchive},
	{"Protobuf 7.37.0", "https://files.pythonhosted.org/packages/ab/dd/0bc7e56284e996545738a7b59fd96c41ace162f6f542aa6a9ddf6e55f670/protobuf-7.37.0-cp310-abi3-manylinux2014_x86_64.whl", 360692, "b711b8fea9ed92527a2239b1fc22b6f70a05ef1d58ff602d4698e35f10b271c7", wheelArchive},
}}

const voiceRepository = "https://huggingface.co/rhasspy/piper-voices/resolve/"

func voiceAssets(model string) assetGroup {
	switch model {
	case "ru_RU-dmitri-medium.onnx":
		const base = voiceRepository + "2f358b6a560e3a913ebf509b2f3344f20b367f94/ru/ru_RU/dmitri/medium/"
		return assetGroup{"voice-dmitri-2f358b6", []downloadAsset{
			{model, base + model, 63221984, "9ed9941bac7373f2ec1be36627e0e71a349a59ca5522d4363fd50701db05193a", fileAsset},
			{model + ".json", base + model + ".json", 5465, "b7ed744f65ec73deb57fc8e419a5db5c0c5532026cf1cd21247f75937b6fbee2", fileAsset},
			{"MODEL_CARD", base + "MODEL_CARD", 454, "4da875aca6642bd96f0327705e874cbbcc44bc1790ee1d08b3fc0eb266523e5d", fileAsset},
		}}
	case "en_US-ljspeech-medium.onnx":
		const base = voiceRepository + "bae641dcb5a608cff81ccaf7ff018baaca1a33e1/en/en_US/ljspeech/medium/"
		return assetGroup{"voice-ljspeech-bae641d", []downloadAsset{
			{model, base + model, 63531379, "6f52a751e2349abe7a76735eb09dc1875298c77ea2342ffd2fef79ff81b87f22", fileAsset},
			{model + ".json", base + model + ".json", 4972, "141d612cc0a95ed7efc1ca936b845c2364967f2e9217c5dbfcf69fc4d6c65860", fileAsset},
			{"MODEL_CARD", base + "MODEL_CARD", 517, "fbee1529c89d36b3fe76d7e9f3f832dce17f44900a52d76a9bda735654766b4d", fileAsset},
		}}
	default:
		panic("unknown managed Piper voice: " + model)
	}
}
