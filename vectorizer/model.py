import psutil
import os
import torch
from sentence_transformers import SentenceTransformer

def print_memory_usage(stage: str):
    process = psutil.Process(os.getpid())
    mem_info = process.memory_info()
    rss_gb = mem_info.rss / 1024**3  # Resident Set Size — реально занятая RAM
    vms_gb = mem_info.vms / 1024**3  # Virtual Memory Size
    print(f"[{stage}] RAM usage: RSS = {rss_gb:.3f} GB, VMS = {vms_gb:.3f} GB")

# --- Измеряем до загрузки модели ---
print_memory_usage("Before model load")

# --- Загружаем модель ---
model = SentenceTransformer(
    "intfloat/multilingual-e5-large-instruct",
    device="cpu",  # или "cuda"
    trust_remote_code=True,
    model_kwargs={"torch_dtype": torch.float16}  # если хочешь экономить
)

# --- Измеряем сразу после загрузки ---
print_memory_usage("After model load")

# Делаем один inference — иногда память ещё растёт
embeddings = model.encode(["тестовый текст"])
print_memory_usage("After first inference")