FROM scratch
ARG TARGETARCH
COPY dist/linux-${TARGETARCH}/switchboard /bin/switchboard
COPY --chown=65532:65532 docker/data/ /data/
ENV SWITCHBOARD_DATA=/data SWITCHBOARD_CONTAINER=1 HOME=/data PATH=/bin
USER 65532:65532
VOLUME ["/data"]
EXPOSE 8787
ENTRYPOINT ["/bin/switchboard"]
CMD ["serve"]
