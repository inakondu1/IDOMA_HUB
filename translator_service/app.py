import os
from contextlib import asynccontextmanager

import torch
from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field
from transformers import AutoModelForSeq2SeqLM, AutoTokenizer


MODEL_ID = os.getenv("IDOMA_MODEL_ID", "mrheartng/idu-eng-translator")
DEVICE = "cuda" if torch.cuda.is_available() else "cpu"
MAX_INPUT_CHARS = 4000


@asynccontextmanager
async def lifespan(app: FastAPI):
    token = os.getenv("HF_TOKEN") or None
    app.state.tokenizer = AutoTokenizer.from_pretrained(MODEL_ID, token=token)
    app.state.model = AutoModelForSeq2SeqLM.from_pretrained(
        MODEL_ID, token=token, torch_dtype="auto"
    ).to(DEVICE)
    app.state.model.eval()
    yield


app = FastAPI(title="IDOMA HUB translator service", lifespan=lifespan)


class TranslationInput(BaseModel):
    text: str = Field(min_length=1, max_length=MAX_INPUT_CHARS)
    source_language: str = "eng_Latn"
    target_language: str = "idu_Latn"


class TranslationOutput(BaseModel):
    translation: str


@app.get("/health")
def health():
    return {"status": "ok", "device": DEVICE, "model": MODEL_ID}


@app.post("/translate", response_model=TranslationOutput)
def translate(payload: TranslationInput):
    supported = {"eng_Latn", "idu_Latn"}
    if payload.source_language not in supported or payload.target_language not in supported:
        raise HTTPException(status_code=400, detail="Only English and Idoma are supported")
    if payload.source_language == payload.target_language:
        raise HTTPException(status_code=400, detail="Source and target languages must differ")

    tokenizer = app.state.tokenizer
    model = app.state.model
    tokenizer.src_lang = payload.source_language
    target_id = tokenizer.convert_tokens_to_ids(payload.target_language)
    if target_id == tokenizer.unk_token_id:
        raise HTTPException(status_code=500, detail="Model tokenizer does not recognize the target language")

    inputs = tokenizer(payload.text, return_tensors="pt", truncation=True, max_length=512)
    inputs = {key: value.to(DEVICE) for key, value in inputs.items()}
    with torch.inference_mode():
        output = model.generate(
            **inputs,
            forced_bos_token_id=target_id,
            max_new_tokens=256,
            num_beams=4,
        )
    result = tokenizer.decode(output[0], skip_special_tokens=True).strip()
    if not result:
        raise HTTPException(status_code=502, detail="Model returned an empty translation")
    return TranslationOutput(translation=result)
