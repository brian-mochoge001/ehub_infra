import { Module } from '@nestjs/common';
import { AppController } from './app.controller';
import { AppService } from './app.service';
import { ProductController } from './product/product.controller';
import { ProductService } from './product/product.service';
import { DatabaseService } from './database.service';
import { MarketplaceController } from './marketplace.controller';
import { CategoryController } from './category.controller';

@Module({
  imports: [],
  controllers: [AppController, ProductController, MarketplaceController, CategoryController],
  providers: [DatabaseService, AppService, ProductService],
})
export class AppModule {}
