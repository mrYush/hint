ARG BASE=scratch
FROM ${BASE}
COPY . /input/
RUN ["/input/probe", "build"]
ENTRYPOINT ["/input/probe", "run"]
