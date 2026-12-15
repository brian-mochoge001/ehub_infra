import { Module } from '@nestjs/common';
import { AppController } from './app.controller';
import { AppService } from './app.service';
import { ListingController } from './listing/listing.controller';
import { ListingService } from './listing/listing.service';
import { DatabaseService } from './database.service';

@Module({
  imports: [],
  controllers: [AppController, ListingController],
  providers: [DatabaseService, AppService, ListingService],
})
export class AppModule {}
