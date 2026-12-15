import { Controller, Get, Param, Query } from '@nestjs/common';
import { ProductFilters, ProductService } from './product.service';

function bool(value: string | undefined, fallback = false) {
  if (value === undefined) return fallback;
  return value === 'true' || value === '1';
}

function number(value: string | undefined) {
  if (value === undefined || value.trim() === '') return undefined;
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

@Controller('products')
export class ProductController {
  constructor(private readonly productService: ProductService) {}

  @Get('categories')
  getCategories() {
    return this.productService.listCategories();
  }

  @Get('brands')
  getBrands(
    @Query('category_id') categoryId?: string,
    @Query('include_descendants') includeDescendants?: string,
  ) {
    return this.productService.listBrands(
      categoryId,
      bool(includeDescendants, Boolean(categoryId)),
    );
  }

  @Get('models')
  getModels(
    @Query('brand_id') brandId?: string,
    @Query('category_id') categoryId?: string,
  ) {
    return this.productService.listModels(brandId, categoryId);
  }

  @Get('featured')
  async getFeatured(@Query('limit') limit = '10', @Query('offset') offset = '0') {
    return this.productService.getFeaturedProducts(Number(limit), Number(offset));
  }

  @Get('flash-sale')
  async getFlashSale(@Query('limit') limit = '10', @Query('offset') offset = '0') {
    return this.productService.getFlashSaleProducts(Number(limit), Number(offset));
  }

  @Get('flash-sales')
  async getFlashSales(@Query('limit') limit = '10', @Query('offset') offset = '0') {
    return this.productService.getFlashSaleProducts(Number(limit), Number(offset));
  }

  @Get()
  async list(
    @Query('limit') limit = '10',
    @Query('offset') offset = '0',
    @Query('is_featured') isFeatured = 'false',
    @Query('is_flash_sale') isFlashSale = 'false',
    @Query('featured') featured?: string,
    @Query('flash_sale') flashSale?: string,
    @Query('on_sale') onSale?: string,
    @Query('normal_sale') normalSale?: string,
    @Query('category_id') categoryId?: string,
    @Query('brand_id') brandId?: string,
    @Query('model_id') modelId?: string,
    @Query('include_descendants') includeDescendants?: string,
    @Query('q') q?: string,
    @Query('search') search?: string,
    @Query('min_price') minPrice?: string,
    @Query('max_price') maxPrice?: string,
    @Query('sort') sort?: string,
  ) {
    const filters: ProductFilters = {
      categoryId,
      includeDescendants: includeDescendants ? bool(includeDescendants) : Boolean(categoryId),
      brandId,
      modelId,
      search: q || search,
      onSale: bool(onSale),
      normalSale: bool(normalSale),
      flashSale: bool(flashSale) || bool(isFlashSale),
      featured: bool(featured) || bool(isFeatured),
      minPrice: number(minPrice),
      maxPrice: number(maxPrice),
      sort,
    };
    const page = await this.productService.listProducts(
      filters,
      Number(limit),
      Number(offset),
    );
    return page.products;
  }

  @Get(':id')
  getById(@Param('id') id: string) {
    return this.productService.getProductById(id);
  }
}
