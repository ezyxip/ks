import os

import torch
from fastapi import FastAPI, Depends, HTTPException, status
from fastapi.security import APIKeyHeader
from pydantic import BaseModel
from sentence_transformers import SentenceTransformer
from typing import List

MODEL_NAME = "intfloat/multilingual-e5-large-instruct"
DEVICE = "cuda" if torch.cuda.is_available() else "cpu"

model: SentenceTransformer | None = None


def load_model() -> SentenceTransformer:
    global model
    if model is None:
        print(f"Загрузка модели {MODEL_NAME} на устройство {DEVICE}...")
        model = SentenceTransformer(
            MODEL_NAME,
            device=DEVICE,
            trust_remote_code=True,
            model_kwargs={"torch_dtype": torch.float16},
        )
        print(f"Модель {MODEL_NAME} успешно загружена на {DEVICE}.")
    return model


load_model()


class TextList(BaseModel):
    texts: List[str]


class EmbeddingResponse(BaseModel):
    embeddings: List[List[float]]


api_key_header = APIKeyHeader(name="X-API-Key", auto_error=False)

EXPECTED_API_KEY = os.getenv("EMBEDDING_API_KEY")


def get_api_key(api_key: str = Depends(api_key_header)):
    if EXPECTED_API_KEY and api_key != EXPECTED_API_KEY:
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED,
            detail="Invalid API Key",
        )
    return api_key


app = FastAPI(
    title="Text Vectorization Service",
    description=f"REST API для получения эмбеддингов с помощью модели {MODEL_NAME}.",
    version="1.0.0",
)


@app.get("/")
async def root():
    return {
        "status": "Service is running",
        "model": MODEL_NAME,
        "device": DEVICE,
    }


@app.post("/v1/embed", response_model=EmbeddingResponse, dependencies=[Depends(get_api_key)])
async def embed_texts(data: TextList):
    if not data.texts:
        return EmbeddingResponse(embeddings=[])

    prefixed_texts = [f"query: {text}" for text in data.texts]

    embeddings = model.encode(
        prefixed_texts,
        normalize_embeddings=True,
        convert_to_tensor=False,
        batch_size=32,
        show_progress_bar=False,
    )

    embeddings_list = embeddings.tolist()

    return EmbeddingResponse(embeddings=embeddings_list)


if __name__ == "__main__":
    import uvicorn

    port = int(os.getenv("PORT", 8000))
    workers = int(os.getenv("WORKERS", 1))

    uvicorn.run(
        "main:app",
        host="0.0.0.0",
        port=port,
        workers=workers,
        log_level="info",
    )
