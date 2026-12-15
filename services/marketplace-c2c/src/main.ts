import { NestFactory } from '@nestjs/core';
import { AppModule } from './app.module';
import { startGrpcServer } from './grpc';

async function bootstrap() {
  const app = await NestFactory.create(AppModule);
  app.setGlobalPrefix('api/v1');
  await app.listen(process.env.PORT || 9006);

  const grpcPort = Number(process.env.GRPC_PORT || 9106);
  await startGrpcServer(app, grpcPort);
  console.log(`marketplace-c2c gRPC service listening on :${grpcPort}`);
}

bootstrap();
