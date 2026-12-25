'use strict';
const fs = require('node:fs');
const tls = require('node:tls');

const read = (name) => fs.readFileSync(`/shared/${name}`);
const rules = { minVersion: 'TLSv1.3', ciphers: 'TLS_AES_256_GCM_SHA384', ecdhCurve: 'MLKEM1024' };

function serve() {
  if (!fs.existsSync('/shared/ca.pem')) {
    setTimeout(serve, 100);
    return;
  }
  const server = tls.createServer({ ...rules, key: read('server.key'), cert: read('server.pem') }, (socket) => socket.end());
  server.on('tlsClientError', (error) => console.log(`refused: ${error.code}`));
  server.listen(8443, () => {
    const own = tls.connect({ ...rules, port: 8443, servername: 'localhost', ca: read('ca.pem') }, () => {
      console.log('ready');
      own.end();
    });
    own.on('error', (error) => {
      console.error(error);
      process.exit(1);
    });
  });
}

serve();
