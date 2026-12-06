# Optional Idoma translation model service

This service runs separately from the Go app and exposes the small HTTP contract used by IDOMA HUB.

## Before downloading the model

The `mrheartng/idu-eng-translator` model is gated on Hugging Face and is listed as CC-BY-NC-4.0. A Hugging Face account must be granted access before its weights can be downloaded. Review and accept those terms yourself, and use it only if the non-commercial license fits your deployment. The model owner says it is fine-tuned on an Idoma/English corpus; have fluent Idoma speakers review outputs before relying on them.

## Run locally

Use Python 3.10 or newer. Install a PyTorch build appropriate for your machine (CPU or CUDA), then install the remaining dependencies:

```powershell
python -m venv .venv
.\.venv\Scripts\Activate.ps1
python -m pip install -r translator_service\requirements.txt
$env:HF_TOKEN = "your Hugging Face token with approved model access"
python -m uvicorn translator_service.app:app --host 127.0.0.1 --port 8001
```

Do not commit the token. The model is loaded at service startup, so the first run can take a while and needs sufficient memory; a CUDA GPU is recommended.

Then configure the Go app with:

```powershell
$env:IDOMA_TRANSLATOR_URL = "http://127.0.0.1:8001/translate"
```

The Go translator calls the model first and continues to show saved dictionary matches below it. If the service is not configured, the existing database search remains available.
