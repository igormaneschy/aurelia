const readline = require('node:readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });
let active = '';
let canceled = '';

rl.on('line', (line) => {
    const req = JSON.parse(line);
    const emit = (event, fields) => {
        process.stdout.write(JSON.stringify({ event, request_id: req.request_id, ...fields }) + '\n');
    };
    switch (req.command) {
        case 'query':
            active = req.request_id;
            if (req.prompt !== 'silent') emit('system', {});
            break;
        case 'cancel':
            if (active === req.target_request_id) {
                canceled = active;
                active = '';
            }
            // Deliberately never ack: the caller must not wait for cleanup.
            break;
        case 'ping':
            emit('pong', { content: active ? `active:${active}` : `canceled:${canceled}` });
            break;
    }
});
