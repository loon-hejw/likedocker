FROM python:3.12-slim
WORKDIR /workspace
COPY kernel.py /usr/local/bin/likedocker-code-kernel
RUN chmod 0755 /usr/local/bin/likedocker-code-kernel
CMD ["python3", "/usr/local/bin/likedocker-code-kernel"]
