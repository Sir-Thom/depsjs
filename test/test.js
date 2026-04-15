// Deprecated APIs for testing

// process.binding (deprecated since v10)
process.binding('http_parser');

// url.parse (deprecated since v11)
const url = require('url');
url.parse('https://example.com');

// new Buffer (deprecated since v6)
const buf = new Buffer(10);

// util.print (deprecated since v4)
const util = require('util');
util.print('hello\n');

// punycode module (deprecated since v7)
require('punycode');

// fs.exists (deprecated since v1)
const fs = require('fs');
fs.exists('/tmp', (exists) => {});

// lchmod (deprecated since v0.4.7)
fs.lchmod('/tmp/test', 0o777, () => {});

// crypto.fips (deprecated since v10)
const crypto = require('crypto');
if (crypto.fips) {}
