import { NestFactory } from '@nestjs/core';
import { AppModule } from './app.module';
import { startGrpcServer } from './grpc';

async function bootstrap() {
  const app = await NestFactory.create(AppModule);
  app.setGlobalPrefix('api/v1');
  await app.listen(process.env.PORT || 9005);

  const grpcPort = Number(process.env.GRPC_PORT || 9105);
  await startGrpcServer(app, grpcPort);
  console.log(`marketplace-b2b gRPC service listening on :${grpcPort}`);
}

bootstrap();
