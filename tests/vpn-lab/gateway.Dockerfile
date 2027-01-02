ARG GATEWAY=cask:managed-vpn
FROM ${GATEWAY}
RUN mv /gluetun-entrypoint /gluetun-real
COPY --chmod=755 tests/vpn-lab/gluetun.sh /gluetun-entrypoint
COPY tests/vpn-lab/gateway.sh /
ENTRYPOINT ["sh", "/gateway.sh"]
