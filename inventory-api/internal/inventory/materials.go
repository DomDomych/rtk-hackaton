package inventory

import (
	"slices"
	"sort"
	"strings"
)

type Material struct {
	SKU  string `json:"sku"`
	Name string `json:"name"`
}

type NewRequestItem struct {
	Name         string
	Quantity     int64
	InitialStock *int64
}

func (tx *Tx) Materials() []Material {
	materials := make([]Material, 0, len(tx.state.materials))
	for _, material := range tx.state.materials {
		materials = append(materials, material)
	}
	sort.Slice(materials, func(a, b int) bool {
		left, right := strings.ToLower(materials[a].Name), strings.ToLower(materials[b].Name)
		if left != right {
			return left < right
		}
		return materials[a].SKU < materials[b].SKU
	})
	return materials
}

func (tx *Tx) findMaterial(name string) (Material, bool) {
	for _, material := range tx.state.materials {
		if strings.EqualFold(material.Name, name) {
			return material, true
		}
	}
	return Material{}, false
}

func (tx *Tx) putMaterial(material Material) {
	before, existed := tx.state.materials[material.SKU]
	tx.recordUndo(func() {
		if existed {
			tx.state.materials[material.SKU] = before
		} else {
			delete(tx.state.materials, material.SKU)
		}
	})
	tx.state.materials[material.SKU] = material
}

func (tx *Tx) requireMaterial(sku string) error {
	if _, ok := tx.state.materials[sku]; !ok {
		return newError(CodeMaterialNotFound, "Материал не найден в реестре")
	}
	return nil
}

func (tx *Tx) createMaterial(sku, name string) (Material, error) {
	name = strings.TrimSpace(name)
	if err := validateName("name", name); err != nil {
		return Material{}, err
	}
	if _, found := tx.findMaterial(name); found {
		return Material{}, newError(CodeMaterialExists, "Материал с таким названием уже существует")
	}
	if _, found := tx.state.materials[sku]; found {
		return Material{}, newError(CodeMaterialExists, "Код материала уже используется")
	}
	material := Material{SKU: sku, Name: name}
	tx.putMaterial(material)
	return material, nil
}

func (s *Service) CreateMaterial(name, version string) (StateView, error) {
	return s.changeMaterial(version, func(tx *Tx) error {
		_, err := tx.createMaterial("MAT-"+s.newID(), name)
		return err
	})
}

func (s *Service) RenameMaterial(sku, name, version string) (StateView, error) {
	return s.changeMaterial(version, func(tx *Tx) error {
		if err := tx.requireMaterial(sku); err != nil {
			return err
		}
		name = strings.TrimSpace(name)
		if err := validateName("name", name); err != nil {
			return err
		}
		if match, found := tx.findMaterial(name); found && match.SKU != sku {
			return newError(CodeMaterialExists, "Материал с таким названием уже существует")
		}
		tx.putMaterial(Material{SKU: sku, Name: name})
		return nil
	})
}

func (s *Service) DeleteMaterial(sku, version string) (StateView, error) {
	return s.changeMaterial(version, func(tx *Tx) error {
		if err := tx.requireMaterial(sku); err != nil {
			return err
		}
		for key, row := range tx.state.stock {
			if key.SKU != sku {
				continue
			}
			if row.OnHand != 0 || row.Reserved != 0 || row.Held != 0 {
				return newError(CodeMaterialInUse, "На складах остались единицы этого материала")
			}
			tx.DeleteStock(key.WarehouseID, sku)
		}
		for _, request := range tx.state.requests {
			if containsMaterial(request.Items, sku) {
				return newError(CodeMaterialInUse, "Материал используется в заявках")
			}
		}
		for _, shipment := range tx.state.shipments {
			if containsMaterial(shipment.Items, sku) {
				return newError(CodeMaterialInUse, "Материал используется в перевозках")
			}
		}
		previous := tx.state.materials[sku]
		tx.recordUndo(func() { tx.state.materials[sku] = previous })
		delete(tx.state.materials, sku)
		return nil
	})
}

func containsMaterial(items []ItemQuantity, sku string) bool {
	return slices.ContainsFunc(items, func(item ItemQuantity) bool { return item.SKU == sku })
}

func (s *Service) changeMaterial(version string, change func(*Tx) error) (StateView, error) {
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		if err := tx.checkVersion(version); err != nil {
			return err
		}
		if err := change(tx); err != nil {
			return err
		}
		tx.BumpVersion()
		view = tx.StateView()
		return nil
	})
	return view, err
}
