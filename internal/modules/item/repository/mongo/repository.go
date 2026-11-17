package mongo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"go-bootstrap/internal/modules/item/domain"
)

const itemsCollectionName = "items"

type ItemRepository struct {
	collection *mongo.Collection
}

func NewItemRepository(db *mongo.Database) *ItemRepository {
	return &ItemRepository{collection: db.Collection(itemsCollectionName)}
}

func (r *ItemRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "sku", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "status", Value: 1}, {Key: "created_at", Value: -1}}},
	})
	if err != nil {
		return fmt.Errorf("ensure items indexes: %w", err)
	}
	return nil
}

type itemModel struct {
	ID          bson.ObjectID `bson:"_id,omitempty"`
	Title       string        `bson:"title"`
	Description string        `bson:"description,omitempty"`
	SKU         string        `bson:"sku"`
	Price       float64       `bson:"price"`
	Currency    string        `bson:"currency"`
	Status      string        `bson:"status"`

	Version       int `bson:"version"`
	SchemaVersion int `bson:"schema_version"`

	CreatedAt time.Time `bson:"created_at"`
	UpdatedAt time.Time `bson:"updated_at"`
}

func itemFromDomain(item domain.Item) (itemModel, error) {
	model := itemModel{
		Title:         item.Title,
		Description:   item.Description,
		SKU:           item.SKU,
		Price:         item.Price,
		Currency:      item.Currency,
		Status:        string(item.Status),
		Version:       item.Version,
		SchemaVersion: item.SchemaVersion,
		CreatedAt:     item.CreatedAt,
		UpdatedAt:     item.UpdatedAt,
	}
	if item.ID != "" {
		id, err := bson.ObjectIDFromHex(item.ID)
		if err != nil {
			return itemModel{}, fmt.Errorf("parse item id: %w", err)
		}
		model.ID = id
	}
	return model, nil
}

func (m itemModel) toDomain() domain.Item {
	return domain.Item{
		ID:            m.ID.Hex(),
		Title:         m.Title,
		Description:   m.Description,
		SKU:           m.SKU,
		Price:         m.Price,
		Currency:      m.Currency,
		Status:        domain.ItemStatus(m.Status),
		Version:       m.Version,
		SchemaVersion: m.SchemaVersion,
		CreatedAt:     m.CreatedAt,
		UpdatedAt:     m.UpdatedAt,
	}
}

func (r *ItemRepository) Create(ctx context.Context, item domain.Item) (domain.Item, error) {
	model, err := itemFromDomain(item)
	if err != nil {
		return domain.Item{}, err
	}
	model.ID = bson.NewObjectID()

	if _, err := r.collection.InsertOne(ctx, model); err != nil {
		return domain.Item{}, fmt.Errorf("insert item: %w", err)
	}
	return model.toDomain(), nil
}

func (r *ItemRepository) FindByID(ctx context.Context, id string) (domain.Item, error) {
	objID, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return domain.Item{}, nil
	}

	var model itemModel
	err = r.collection.FindOne(ctx, bson.M{"_id": objID}).Decode(&model)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return domain.Item{}, nil
		}
		return domain.Item{}, fmt.Errorf("find item by id: %w", err)
	}
	return model.toDomain(), nil
}

func (r *ItemRepository) FindPage(ctx context.Context, offset, limit int) ([]domain.Item, error) {
	opts := options.Find().
		SetSkip(int64(offset)).
		SetLimit(int64(limit)).
		SetSort(bson.D{{Key: "created_at", Value: -1}})

	cursor, err := r.collection.Find(ctx, bson.M{}, opts)
	if err != nil {
		return nil, fmt.Errorf("find items page: %w", err)
	}
	defer cursor.Close(ctx)

	var models []itemModel
	if err := cursor.All(ctx, &models); err != nil {
		return nil, fmt.Errorf("decode items page: %w", err)
	}

	res := make([]domain.Item, len(models))
	for i, m := range models {
		res[i] = m.toDomain()
	}
	return res, nil
}

func (r *ItemRepository) Count(ctx context.Context) (int64, error) {
	count, err := r.collection.CountDocuments(ctx, bson.M{})
	if err != nil {
		return 0, fmt.Errorf("count items: %w", err)
	}
	return count, nil
}

func (r *ItemRepository) UpdateWithVersion(ctx context.Context, item domain.Item, expectedVersion int) (domain.Item, bool, error) {
	objID, err := bson.ObjectIDFromHex(item.ID)
	if err != nil {
		return domain.Item{}, false, fmt.Errorf("parse item id: %w", err)
	}

	filter := bson.M{
		"_id":     objID,
		"version": expectedVersion,
	}

	nextVersion := expectedVersion + 1
	update := bson.M{
		"$set": bson.M{
			"title":       item.Title,
			"description": item.Description,
			"price":       item.Price,
			"currency":    item.Currency,
			"status":      string(item.Status),
			"version":     nextVersion,
			"updated_at":  item.UpdatedAt,
		},
	}

	res, err := r.collection.UpdateOne(ctx, filter, update)
	if err != nil {
		return domain.Item{}, false, fmt.Errorf("update item with version: %w", err)
	}

	if res.MatchedCount == 0 {
		return domain.Item{}, false, nil
	}

	item.Version = nextVersion
	return item, true, nil
}

func (r *ItemRepository) Delete(ctx context.Context, id string) error {
	objID, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return fmt.Errorf("parse item id: %w", err)
	}

	_, err = r.collection.DeleteOne(ctx, bson.M{"_id": objID})
	if err != nil {
		return fmt.Errorf("delete item: %w", err)
	}
	return nil
}
