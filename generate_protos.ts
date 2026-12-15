import { execSync } from 'child_process';
import path from 'path';

// Protobuf contracts live under proto/<service>/<service>.proto.
// They are compiled with buf into the shared Go module at packages/proto,
// which every Go service imports as `ehub/proto/<service>`.
const protoDir = path.join(__dirname, 'proto');

console.log('Generating Go + gRPC code with buf...');
try {
  execSync('buf generate', { cwd: protoDir, stdio: 'inherit' });
  console.log('Generated Go + gRPC code into packages/proto');
} catch (error) {
  console.error(
    'buf generate failed. Ensure buf, protoc-gen-go and protoc-gen-go-grpc are installed and on PATH.',
  );
  console.error(error);
  process.exit(1);
}
